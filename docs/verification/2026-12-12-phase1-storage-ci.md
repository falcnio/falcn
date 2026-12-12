# Phase 1 storage + CI verification — Lane 4 (2026-12-12)

Branch `phase0-engineering-completion`. Lane 4 changes are **uncommitted**
in-tree (this lane does not commit). Shared tree note: other Phase 1 lanes
(dir-owned packages outside Lane 4, e.g. gateway auth work) were editing
this working tree concurrently during verification; results below are a
snapshot and attribute failures by package.

## Delivered

1. **Typed-payload enforcement** (`libs/eventstore/store.go`): `Append`'s
   pure `precheck` now calls `validateTypedPayload`, which after the
   bounded-JSON check strictly decodes (unknown fields rejected) and runs
   the per-family `Validate()` for `catalog.collection_added`,
   `catalog.supply_changed`, `item.minted`, `item.owner_changed`,
   `listing.created`, `listing.price_changed`, `listing.removed`, and
   `name.state_changed`. Failures return an error matching `ErrInvalid`,
   `ErrInvalidPayload` (new, this package), and
   `events.ErrInvalidPayload`, before any database write. Unknown event
   types are rejected via `events.KnownType`. The persisted row read back
   in `Append` is re-checked (defence in depth). Pure unit tests in
   `libs/eventstore/precheck_test.go` need no database; the DB-gated
   `TestDurableAppendSemantics` also asserts rejected appends consume no
   sequence.
2. **Migration runner** (`services/migrate`, `services/migrate/cmd/migrate`):
   discovers `ops/postgres/NNN_*.sql` (validates names, rejects duplicate
   numbers, sorts), computes LF-normalized SHA-256 checksums, and applies
   pending files in order under a `pg_advisory_lock` on one connection.
   `schema_migrations` keeps its 001 shape (`version`, `applied_at`); the
   runner adds a nullable `checksum` column only if missing (creating the
   table itself is left to 001, so fresh databases replay unchanged).
   Already-applied files with mismatching recorded checksums refuse the
   whole run (`ErrChecksumDrift`, planned before anything executes);
   legacy psql-applied rows with NULL checksum are adopted (backfilled) on
   first runner contact. No drop/reset functionality exists. Pure
   discovery/plan/checksum logic is unit-tested without a database; `-dry-run`
   lists the plan inputs without contacting a database.
3. **Migration 005** (`ops/postgres/005_projector_pending_quarantine.sql`,
   new file; 001–004 untouched): `items.pending_owner_kind INT`,
   `items.pending_owner_wallet TEXT`,
   `items.pending_owner_checked_at TIMESTAMPTZ` (all nullable),
   `projection_quarantine(event_id TEXT PRIMARY KEY, seq BIGINT NOT NULL,
   reason TEXT NOT NULL, quarantined_at TIMESTAMPTZ NOT NULL DEFAULT now())`,
   plus `events_event_type_known`, a CHECK mirroring `events.KnownType`
   for direct `append_event` callers (Go remains the per-family payload
   authority; no SQL duplication of payload rules).
4. **Baseline-relative constraints SQL**
   (`tests/integration/postgres_constraints.sql`): captures
   `baseline_seq` first and asserts `baseline_seq+1/+2` deltas instead of
   absolute 1/2, so it can pass on the populated dedicated test database.
   Final `ROLLBACK` kept. Added 005 coverage: pending columns start NULL,
   round-trip, return to NULL; quarantine insert/default timestamp,
   duplicate-PK and NULL-reason rejection; unknown event type rejected by
   `append_event` with no sequence consumed.
5. **`ops/check-foundation.sh`**: fresh-database replay now uses the runner
   (twice, proving idempotency) over the loopback-published port instead of
   a psql loop. Hardcoded Compose-default ports (8080/8108/5432) are noted
   in the script header. Safety unchanged: the script still only drops its
   own `lochin_check_$$` database via its trap, and never resets volumes;
   it requires Go on PATH (the `platform` CI job now sets Go up).
6. **CI** (`.github/workflows/ci.yml`): new `postgres-integration` job with
   a `postgres:16.16-alpine` service (the `compose.yaml` pin), SHA-pinned
   actions, `contents: read` inherited. Deviation from a literal single
   `go test ./...` against one database, with reason: the projector and
   coverage DB tests assert whole-database state (a pre-existing/absent
   projector checkpoint, exact applied counts and totals) that parallel
   packages sharing one database would disturb, so the job instead runs
   each DB-gated package (`libs/eventstore`, `libs/projector`,
   `libs/snapshotstats`, `services/api-gateway`, `services/migrate`) on
   its own freshly migrated disposable database: create DB → runner →
   runner again (idempotency) → rollback-only constraints SQL →
   `LOCHIN_TEST_DATABASE_URL=... go test -count=1 <pkg>` → drop only that
   database (also via trap on failure). The contracts job still runs the
   full suite without a database, where DB-gated tests skip as before.

## Verification performed on this host (Windows, Go 1.26.12)

- `go vet ./libs/eventstore/... ./services/migrate/...` — exit 0.
  `go vet ./...` — exit 0.
- `go test -count=1 ./libs/eventstore/... ./services/migrate/...` — all
  pass. DB-gated tests **skip** (no `LOCHIN_TEST_DATABASE_URL`):
  `TestDurableAppendSemantics`, `TestApplyIdempotentOnFullyMigratedDisposableDB`.
  New pure tests pass: precheck valid/invalid/unknown-type/oversize,
  discovery ordering+checksums, rejection of bad migration sets, plan
  apply/skip/adopt/drift/unknown-applied, CRLF checksum normalization,
  cmd dry-run and missing-DSN handling.
- `gofmt -l libs/eventstore services/migrate` — clean. (A full
  `gofmt -l api libs services` lists `services/api-gateway/items_db.go`,
  a Lane 3 file outside this lane's ownership.)
- `go run ./services/migrate/cmd/migrate -dir ops/postgres -dry-run`:
  ```
  001_foundation	9e4e2d81c1013476b1c879c9f8d5e6c34b0bf992391e3f27c8ca30852bac6d09
  002_name_identifier_shape	f237dc595fc31b572d10c19c8a68f4e8c94ee5b2df74c61c0a7f6c8bc8cf8a49
  003_events	0a5c513db3ee5dd07a484a5e1e764c831c6a8ca380a4a165dd6dc6a111c1ad77
  004_collections_nullable_facts	75ec4c66bb597a870ca6024716b05c08aa221cedd95cb407a23c17dfabfbff94
  005_projector_pending_quarantine	71ed58fb7e23a1d9e728cfd9b9a1bc49ae31ad3028f01d3ddf3bdb25b9b889ab
  ```
- `go test -count=1 ./...` — every package passes **except**
  `services/api-gateway`, whose handler tests fail with
  `401 "API authentication is not configured"` at verification time. That
  is concurrent Lane 3 (gateway-owned) work in progress in this shared
  tree, not a Lane 4 package; Lane 4 did not edit gateway files. The full
  suite is therefore **not** claimed green.

## Remaining unverified (exact list)

1. **Fresh-database runner apply (001–005) against real PostgreSQL** —
   not run locally: this host has no `psql`, `postgres`, `pg_isready`, or
   `docker` (each probed, not found). The multi-statement no-argument
   `Exec` path, per-file `BEGIN/COMMIT` handling, advisory lock, and
   `recordChecksum` upsert are unexecuted against a server.
2. **`postgres_constraints.sql` execution** — not run anywhere by this
   lane (fresh or populated dedicated test DB). Baseline-relative deltas,
   005 assertions, and the unknown-type CHECK coverage are reviewed by
   eye only. Fixture identities (`gift_id` 1/2, event ids of repeated
   hex chars, quarantine `repeat('9',64)`/`repeat('8',64)`) assume no
   pre-committed collisions on the target database; the script's own
   rollback means prior script runs leave none.
3. **All DB-gated Go tests** — `TestDurableAppendSemantics` (including
   the new invalid-append assertions), projector/gateway/snapshotstats DB
   tests, and the migrate idempotency test skip locally. They were not
   executed; the new CI job that would run them has not been run (GitHub
   Actions cannot be run from here).
4. **Applying 005 or runner adoption on any existing volume** (including
   the dedicated test server and a Compose volume initialized by
   `docker-entrypoint-initdb.d`, whose `schema_migrations` rows have no
   checksum) — not performed. First runner contact adds the nullable
   `checksum` column and, for legacy NULL rows, trusts the current file
   bytes when backfilling (before that first contact, drift in an
   already-applied file is undetectable — documented in `Plan`).
5. **`ops/check-foundation.sh` end-to-end** — `bash -n` syntax check only
   (exit 0). Unverified: Compose stack bring-up, host-to-container
   loopback DSN, and `POSTGRES_PASSWORD` matching a customized `.env`
   (script falls back to the local-test default).
6. **`postgres-integration` CI job** — YAML parses
   (`python -c yaml.safe_load`: jobs `contracts-and-unit`, `platform`,
   `postgres-integration`) and its embedded bash passes `bash -n`, but
   the job itself is unexecuted: service health options, the
   `apt-get install postgresql-client` step,
   `DROP DATABASE ... WITH (FORCE)` on PostgreSQL 16.16, and the
   per-package loop are all unverified on GitHub runners.
7. **Linux race detector** for the new code — host is Windows; CI's
   contracts job runs `-race` on Linux but that job was not run here.
8. **Direct-SQL `append_event` callers** bypass Go per-family payload
   validation; only the 005 known-event-type CHECK applies in the
   database. A known-type but typed-invalid payload inserted by direct
   SQL is still possible today (accepted limitation; a future DB-side
   validation function would risk Go/SQL drift, so it was not added).
9. **Known event types without a typed payload struct**
   (`catalog.attributes_changed`, `item.custody_changed`, `item.crafted`,
   `item.burned`, `item.fields_changed`, `sale.completed`, `offer.*`,
   `auction.*`, `media.*`, `system.coverage_gap_*`) fall back to
   bounded-JSON-only checks in `Append` until a struct and a dispatch
   case land with their adapters. This is tested and documented in code,
   but it is not typed enforcement for those families.
10. **CRLF checksum normalization against a real recorded database** —
    unit-tested purely; a checksum recorded on Linux and verified from a
    CRLF elsewhere (or vice versa) is unexecuted (see item 1).

SQL syntax sanity for 005 and the constraints script is by careful
review against 001–004 conventions only; no local PostgreSQL was
available to parse or execute them (item 1/2).
