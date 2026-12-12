# Phase 1 guarded projection rebuild — verification evidence (2026-12-12)

Lane 4 of 5 (continuation), branch `phase1-continuation`, in-tree
uncommitted work owned strictly by `services/projector/**` plus this
file. `libs/projector` (Lane 2's `Apply`/`ApplyDetailed`, quarantine
and pending/final semantics) is consumed read-only; no eventstore,
gateway, migration or shared-doc files were edited by this lane.

## Why this exists (plan §8.6, §12.2; Lane 2 design record)

`docs/verification/2026-12-12-phase1-projector.md` §5 established:
projection version stays 1, an in-place version bump cannot repair
already-misprojected rows (mint `DO NOTHING`, `last_seq` guards), so a
database that projected pending transfers into `owner_wallet` needs a
rebuild from the durable log. Plan §8.6's full answer is a **shadow**
rebuild (side tables, row-count/sampled-equality checks, swap). This
lane delivers the completable single-database repair path: clear
projector-written state and replay the immutable log from seq 0 with
the corrected projector. It makes no shadow/blue-green claim.

## Design

`services/projector/rebuild.go` — `Rebuild(ctx, db, opts)`:

1. **Clear+reset transaction (commit = point of no return for
   projected state only).** Verifies the database-name guard against
   live `current_database()`, takes `ACCESS EXCLUSIVE` locks on every
   table it writes (serializing against a running loop's Apply
   batches for the clear), captures before-counts/checkpoint, deletes
   in FK order — `item_media`, `listings`, `items`, `attributes`,
   `names`, `projection_quarantine`, `collections` — resets the
   `catalog-items` v1 checkpoint to 0, commits atomically.
2. **Replay (separate transactions).** Only after that commit,
   `ApplyUntilDrained` (the runner's existing drain) replays the log
   from seq 0 through unchanged `libs/projector` Apply batches.
   Envelope finality is re-applied by the projector itself, so §12.2
   pending→final transitions reproduce exactly (pending writes only
   `pending_owner_*`). Events appended concurrently during replay are
   included in the drain and are visible via `EventsAfter`/
   `LastSeqAfter` in the result instead of a false quiescence claim.
3. **Interrupted replay is recoverable, not catastrophic.** Events
   are never deleted; a crash/signal/error mid-replay leaves
   checkpoint < tail and the next loop/`-once`/`-rebuild` resumes
   from the log. The CLI exits 1 in that case (honest incomplete
   state), with the committed clear counts logged.

Never touched: `events`, `event_sequence` (durable log + sequencer),
`private_subjects` (privacy layer), `schema_migrations`,
`media_assets`. Two deliberate table decisions beyond the literal
task list, recorded here:

- `projection_quarantine` **is** cleared (and counted). It is
  projector output (event_id + seq + reason class, migration 005);
  deterministic replay recreates exactly the rows it re-derives, so
  no information exists only there after a completed rebuild, and
  stale reason classes from a buggy version cannot survive a repair.
- `media_assets` is **retained**. Projector v1 never writes it
  (`media.*` families are counted unprojected skips), so it is not
  projection output and replay could not recreate deleted rows.
  `item_media` (media links) **is** cleared: it FK-references items.
  No writer of either media table exists in-tree today; a future
  media writer must revisit this before rebuilds run against its rows.

Known non-identities after a rebuild (by natural key the state is
identical; these are not): surrogate identity values (`item_id`,
`attr_id`, `listing_id`) are not reset by `DELETE` and differ from
pre-rebuild values, and `DEFAULT now()` timestamps (e.g.
`collections.first_seen_at`) take rebuild-time values. Consumers
caching surrogate ids across a rebuild must not.

## Safety guards (all required, fail loud)

| # | Guard | Mechanism | Failure |
|---|---|---|---|
| 1 | Operator opt-in | env `LOCHIN_ALLOW_PROJECTION_REBUILD` exactly `1` (`RebuildAllowedFromLookup`; `"true"`, `" 1"`, … are not consent) | `ErrRebuildNotAllowed`, CLI exit 2 |
| 2 | Exact DB confirmation | `-confirm-dbname <name>` must equal the target database byte-for-byte, case-sensitive. Checked twice: CLI pre-check parses the DSN (`DBNameFromDSN`, URL and keyword forms; unparseable DSN refuses) and `Rebuild` re-verifies against live `current_database()` inside the transaction | `ErrRebuildDBNameMismatch`, CLI exit 2 |
| 3 | Non-empty reason | `-reason <string>`, whitespace-only rejected. Recorded in logs only (`projection rebuild starting` line) — no new table; keep secrets out of it | `ErrRebuildReasonRequired`, CLI exit 2 |
| 4 | DSN required | `cfg.Validate(true)` like loop/`-replay` modes | exit 2 |
| 5 | Mode exclusivity | `-rebuild` cannot combine with `-once` or `-replay`; `-confirm-dbname`/`-reason` without `-rebuild` refused; default (loop) mode never rebuilds. The loop must be stopped by the operator while a rebuild runs (the clear transaction locks projected tables, so a live loop would block/fail loudly rather than corrupt, but readers would see the empty window) | exit 2 |

Dry run (`-rebuild -dry-run`): same guards, read-only transaction,
reports would-be-cleared counts + checkpoint + log stats, writes
nothing. Logs/results carry counts and sequence numbers only — never
payloads, wallets, slugs or the DSN (`RebuildAttrs`).

## Files changed (this lane only)

- `services/projector/rebuild.go` (new) — guards, DSN-name parser,
  clear+reset transaction, replay drain, result/attrs types.
- `services/projector/rebuild_test.go` (new) — pure guard/DSN unit
  tests + DB-gated rebuild round-trip.
- `services/projector/cmd/projector/main.go` — `-rebuild`,
  `-confirm-dbname`, `-reason` flags, mode-exclusivity validation,
  `runRebuild` (exit 2 guard / exit 1 operational, counts-only logs).
- `docs/verification/2026-12-12-phase1-projection-rebuild.md` — this file.

## Test evidence (Windows workstation, 2026-12-12)

- `go vet ./services/projector/...` — passes. `gofmt -l` clean.
- `go test ./services/projector/... -count=1` (no database) — PASS;
  pure tests run: guard table (opt-in, empty/whitespace reason,
  empty/mismatched/case-differing/space-padded confirmation, unknown
  actual DB), env opt-in exactness, `DBNameFromDSN` (URL + keyword +
  quoted forms, error contains no DSN secret), nil-DB/bad-batch
  rejection, dry-run-without-DB fails closed. `TestRebuildAgainstTestDB`
  SKIPs on `LOCHIN_TEST_DATABASE_URL not set`, as designed.
- `go vet ./...` and `go test ./... -count=1` (no database) — PASS
  for every package at handoff. Parallel lanes' in-flight files were
  present in-tree; none were edited by this lane.
- **Throwaway-cluster DB run** (Lane 2 precedent; PG 17.9 `initdb
  --auth=trust` in `%TEMP%\opencode\lochin-rebuild-pg17-test`,
  loopback 127.0.0.1:55434 only, fresh database
  `lochin_rebuild_test`, migrations 001–006 applied cleanly). No
  real/shared database, volume or test-server resource was touched.
  With `LOCHIN_TEST_DATABASE_URL` pointing at it:
  - `go test ./services/projector/... -run 'TestRebuildAgainstTestDB|TestReplayRecordedFixturesAgainstTestDB'` — PASS, no skips.
    The rebuild test seeds collection + mint (NFT-addressed) +
    **pending** `item.owner_changed` + listing + name, projects and
    asserts pending stayed only in `pending_owner_*` (current owner
    hidden, kind 3); dry-run reports positive would-clear counts and
    leaves snapshot/checkpoint/log byte-identical; wrong-db,
    no-opt-in and blank-reason rebuilds are refused with the right
    sentinel and change nothing; a real rebuild (batch size 2)
    restores a `DeepEqual`-identical scoped snapshot (collection,
    item incl. pending fields and `last_seq`, attributes, listing,
    name), checkpoint back at tail, `events` count and
    `event_sequence` unchanged, `private_subjects` and
    `media_assets` counts unchanged, peeker lag 0.
  - CLI against the same throwaway DB: no-env → exit 2
    (`rebuild_not_allowed`); wrong `-confirm-dbname` → exit 2
    (`rebuild_dbname_mismatch`); blank `-reason` → exit 2
    (`rebuild_reason_required`); `-rebuild -once` → exit 2; no DSN →
    exit 2; `-rebuild -dry-run` → exit 0 reporting
    `checkpoint_before=checkpoint_after=158`, would-clear
    collections=152/items=3/listings=1/names=1; real `-rebuild` →
    exit 0, cleared the same counts, `replay_applied=158`,
    checkpoint 158 = tail, `RebuildBloom-1` pending-only
    (`pending_owner_wallet` set, `owner_wallet` null) verified by SQL.
  The cluster was stopped and its temp directory removed afterwards;
  the database was disposable and is not retained evidence beyond
  this record. A rebuild was never run against any real/shared DB.

## Honest limits / what remains

- **Not §8.6 shadow blue/green.** No side tables, no
  row-count/sampled-equality gate, no atomic swap, no snapshot +
  `seq_cut` recovery (§8.6 recovery order), no measured cold-start
  target. Between the clear commit and drain completion the live
  tables are empty/partial: readers (gateway) see missing data —
  which the project's honesty rules render as unavailable, never
  fabricated — but availability is lost for the window. Deployments
  that cannot tolerate the window need the shadow path; it remains
  future work alongside a projector version bump.
- **Full replay from seq 0 every time** (no snapshot loading), so
  rebuild wall-time grows with log size; unmeasured at scale.
- **Operator quiescence is procedural**: stop the loop before
  rebuilding; concurrent event appends during replay are handled
  (drain includes them) but concurrent readers are not shielded.
- Surrogate identity values and `DEFAULT now()` timestamps are not
  preserved across a rebuild (see Design).
- Linux race-detector run (`go test -race ./...` on Linux per
  AGENTS.md) was not run from this Windows workstation.
- Pre-005 databases (no `projection_quarantine`/pending columns)
  fail loud: the count/lock statements abort the transaction and no
  clear commits. Executed DB evidence used migrations 001–006.
