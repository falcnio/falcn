# Phase 1 scheduler DB wiring — verification (Lane 1 continuation, 2026-12-12)

Branch `phase1-continuation`, uncommitted in-tree. Ownership honoured:
all code changes are under `services/scheduler/**`; this document is the
only other new file. No `libs/*`, gateway, projector-service, migration,
or shared-doc files were edited (concurrent lanes' in-flight files in
the same tree are untouched and noted where relevant). No commit made.

Closes the two DB follow-ups documented in
[2026-12-12-phase1-scheduler.md](2026-12-12-phase1-scheduler.md)
(DB-backed `SnapshotSource`; replacing `MemorySink` with durable append).
Plan sections reread before and after: §6.2.3 (polling loops), §6.9
(completeness engine), §6.10 (scheduler classes), §7.7 (event catalog).

## Files changed

| File | Change |
|---|---|
| `services/scheduler/db.go` (new, 70 lines) | `LOCHIN_DATABASE_URL` handling (`EnvDatabaseURL`, `DSNFromEnv`), `ErrDatabaseConfig`/`ErrDatabaseUnreachable` (DSN-free messages), `OpenDB` (bounded pool + ping) |
| `services/scheduler/db_sink.go` (new, 440) | `DBEventSink` over an `EventAppender` seam mirroring `eventstore.Store.Append`; `BatchEventSink`, `SinkBatchResult`, `SinkStats`, `SinkErrorKind`; constructors incl. `NewDBEventSinkForDB` (real eventstore, production wiring) and FromDSN/FromEnv |
| `services/scheduler/db_snapshot.go` (new, 613) | `PostgresSnapshotSource`; `NumInterval`, `NumIntervalsFromNums`; pure builders `buildKnownFromIntervalRows`, `previousListingFromRow`; `DBSnapshotConfig`/`DBSnapshotInfo`, `ErrSnapshotNotReady`, `ErrSnapshotTooLarge` |
| `services/scheduler/scheduler.go` (modified) | `TaskReport`/`Report` sink accounting (`deduped`, `sink_rejected`, `sink_errors` per type+kind); `emitTaskEvents`/`applySinkOutcome`: batch sinks get bounded groups, plain sinks per-event loop — a rejection never aborts the task's remaining events; context abort does, with unattempted events uncounted |
| `services/scheduler/cmd/scheduler/main.go` (modified) | Opt-in `-db-snapshot`, `-db-sink`, `-db-batch-size` flags; shared-pool wiring after mode validation; payload-free `sink`/`db_snapshot` output keys; safe DB-error stderr lines |
| `services/scheduler/db_sink_test.go` (new, 322) | Fake-appender sink accounting, typed-error surfacing, config fail-closed, log-payload exclusion, context abort, full-sweep rejection reporting (plain-sink and DB-sink paths) |
| `services/scheduler/db_snapshot_test.go` (new, 182) | Pure interval derivation vs coverage predicate, builder corruption/cap rejection, previous-listing row classification, wiring validation |
| `services/scheduler/db_integration_test.go` (new, 226) | Env-gated (`LOCHIN_TEST_DATABASE_URL`) loader+sink round-trip on a disposable DB |
| `services/scheduler/cmd/scheduler/db_mode_test.go` (new, 86) | DB flags require DSN, snapshot-flag conflict, telegram-live refusal precedes DB contact, batch-size validation, unreachable-DSN leak check |

## DB-backed sink semantics

- Every event goes through `eventstore.Append` (typed-payload validation
  and exact-redelivery dedupe stay eventstore's job; scheduler still
  emits unsequenced events). Production wiring is
  `NewDBEventSinkForDB` → real `eventstore.Store`; tests inject a fake
  through the identical `EventAppender` interface.
- Batch honesty: eventstore has no multi-append transaction (each
  `Append` commits its own), so `EmitBatch` groups are bounded
  accounting/logging units (default 100, max 500), **not** atomic
  batches. Events before a rejection stay appended.
- A rejected event (e.g. typed-invalid payload rejected by eventstore)
  is counted, reported by `(event_type, kind, event_id)` in the batch
  result and aggregated per `(event_type, kind)` into
  `TaskReport.SinkErrors` and `Report.SinkErrors`; remaining events in
  the batch/task are still attempted. Any rejection fails the task
  (never a false `ok`). Kinds are safe tokens (`invalid_payload`,
  `conflict`, `invalid_supersedes`, `invalid_event`, `context_*`,
  `operation_failed`); raw error text and payload contents never enter
  reports or logs (log lines carry counts/event types/event ids/kinds
  only — proven by test with a secret-bearing fake error).
- Deduped re-deliveries count inside `Emitted` and separately in
  `Deduped` (task, report, and cumulative `SinkStats`).
- DSN comes only from `LOCHIN_DATABASE_URL`; DB mode with it unset (or
  unreachable, checked by ping at wiring time) fails loud with
  DSN-free errors. No credentials in code, logs, or output.

## Postgres snapshot loader semantics vs gateway coverage

Same rules, different output shape (planner needs nums, coverage needs
counts):

- One read-only repeatable-read transaction, 4 bounded queries total
  (checkpoint, collections, known intervals, active listings) — no N+1.
  Missing `catalog-items` checkpoint → `ErrSnapshotNotReady`, mirroring
  coverage's readiness gate.
- `issued`/`total`/`slug_prefix` from `collections` (post-001+004
  nullable columns). NULL `issued` stays nil → planner skips as
  `denominator_unavailable`, never 0 (coverage's exact null semantics).
  `total` is validated (`total >= issued`) but never a denominator
  (§6.9: expected = `issued`; the planner has no total input).
  `slug_prefix` is copied case-sensitively from the observed column
  only — never derived from a title — and shape-checked via
  `ids.GiftSlugFor(prefix, 1)`.
- Known nums use coverage's exact in-supply predicate
  (`issued IS NOT NULL AND 1 <= num <= issued`, distinct) but as SQL
  gaps-and-islands **intervals** (window `num − row_number()`), so the
  DB→Go transfer is intervals. Go validates/merges intervals (pure
  builder; `Count == Hi−Lo+1`, in-supply range, non-overlap) and then
  expands to `KnownNums`, because `libs/completeness.Compute` consumes
  `[]uint32` — that expansion is capped (defaults: 1,000,000 per
  collection, 5,000,000 total, enforced during the scan and in the
  builder) and fails closed with `ErrSnapshotTooLarge` past the cap.
  Nothing is truncated (truncation would fabricate gaps).
- Previous active listings (`status = 1`, joined items/listings) are
  reconstructed: market 1 (telegram) → `PreviousTelegram`, 2/3
  (fragment/getgems) → `PreviousTON`, `ObservedAt = confirmed_at`
  (projection confirmation watermark, never snapshot-now), validated
  as `sources.Listing` or the snapshot fails closed. Known markets
  4/5/6 (mrkt/portals/tonnel) have no scheduler sweep yet: excluded
  and counted in `DBSnapshotInfo.PreviousSkippedUnsupported`, never
  silently dropped or misrouted. Unknown market/currency ids fail
  closed. Previous set capped (default 500,000) while streaming.
- `PreviousIssued` stays nil (no previous denominator is projected, so
  no mint increase is claimed; gaps classify P2) and `Attempts` stays
  empty (no absent-attempt state is projected) — both documented in
  code, both honest gaps, neither fabricated.

## cmd wiring

Default remains fully offline (`MemorySink` + file/static snapshot,
existing tests unchanged). `-db-snapshot`/`-db-sink` compose with the
existing fixture modes over one shared bounded pool, wired **after**
mode validation: `telegram-live` is still refused before any DB
contact, and `live-ton` still fails per-task with exit 3 and zero
sink calls. `-snapshot` + `-db-snapshot` together is a usage error.
Exit codes unchanged (0 ok, 1 pass error incl. unreachable DB,
2 usage incl. missing DSN, 3 live endpoint missing).

## Test evidence (2026-12-12, Windows workstation, +05:00)

- `gofmt` applied; `go vet ./services/scheduler/...` — clean.
- `go test ./services/scheduler/... -count=1 -v` — **35 PASS, 2 SKIP,
  0 FAIL**. Skips: pre-existing opt-in `TestLiveTONCaptureSaleGated`
  (env unset) and `TestPostgresSnapshotAndSinkRoundTrip` (no
  `LOCHIN_TEST_DATABASE_URL` in that shell — see DB run below).
  New coverage: sink batch continue-after-rejection + dedupe + per-type
  accounting; single-emit typed error; config/DSN fail-closed;
  log-payload exclusion; context-abort accounting; full-sweep
  rejection reported per type on both plain-sink and DB-sink paths;
  interval derivation vs the coverage predicate (unsorted/dup/
  out-of-supply/null/zero cases); builder corruption (count mismatch,
  overlap, out-of-order, unknown gift, nil denominator) and both caps;
  previous-listing mapping (telegram/TON/unsupported/unknown/bad rows);
  cmd DB-flag gating incl. telegram-live-before-DB ordering.
- `go test ./... -count=1` — **all packages pass** (run twice during
  this lane, latest after final gofmt; other lanes were editing
  gateway/projector/money/tonapi in the same tree concurrently —
  migration `006_fx_ticks` appeared mid-lane — but no failure was
  observed in any package at either run).
- **DB-gated integration test — RUN for real, PASS (0.07s)**: no
  usable credentialed Postgres was available locally (the installed
  PG17 service on 5432 requires credentials this lane does not have,
  same as the projector lane recorded), so verification used a
  throwaway PG17 cluster (`initdb --auth=trust`, loopback :55439) in
  the temp dir: fresh DB → `go run ./services/migrate/cmd/migrate`
  (all migrations applied) → `LOCHIN_TEST_DATABASE_URL=… go test -run
  TestPostgresSnapshotAndSinkRoundTrip` PASS. It seeds a collection
  (issued 4, known {1,2,4}, observed prefix), a null-denominator
  collection, mints and an active listing via eventstore+projector,
  then asserts loader output (prefix/issued/known intervals/
  previous telegram), planner output (gap {3} P2 with observed slug;
  null collection `denominator_unavailable`), and a sink batch
  (valid → typed-invalid → redelivery → valid price change:
  emitted 3, deduped 1, rejected 1 `invalid_payload`, invalid event
  absent from the store, valid events persisted). The cluster was
  stopped and deleted afterwards; no existing volume/data touched.
  Honest limitations: (a) verified on PG17 binaries, repo pins PG16
  in compose/CI — the islands SQL is standard PG16-compatible but the
  PG16 run is still CI's to make; (b) like the other DB-gated tests
  it expects a fresh disposable DB per run — a second run against the
  same DB fails its previous-listing assertion because run 1's sink
  events get projected by run 2's seeding Apply (observed once,
  documented in the test).
- Cmd DB-mode smoke against the same throwaway DB:
  `-mode replay -fixture … -db-snapshot -db-sink -db-batch-size 2`
  printed `db_snapshot` info (2 collections, 1 with issued, 3 known
  nums in 2 intervals), report with the null-denominator collection
  skipped and gap=1, and a payload-free `sink` tally; no DSN or
  payload content in stdout. (Fixture gift ≠ DB collections, so the
  planned gift's task failed honestly with ErrNoFixtureData and zero
  events were emitted in that smoke; sink appends via cmd are proven
  by the integration test through the same constructors.)
- Race detector: **NOT RUN** (Windows host, `-race` needs cgo, as the
  prior scheduler lane recorded). Run on Linux/CI:
  `go test -race ./services/scheduler/...`.
- No live Telegram/TON calls, no credentials loaded, no network in
  unit tests (malformed-DSN tests fail at parse time).

## Remaining live wiring gaps (not invented here)

1. **Live Telegram resale source**: still replay-only. Live MTProto
   polling remains gated on deployed session custody; `-db-snapshot`/
   `-db-sink` compose with fixture sources today. `telegram-live`
   stays refused.
2. **Live TON paged endpoint**: unchanged fail-closed stub (exit 3,
   no network, no events — DB flags do not unblock it). Missing
   pieces as previously documented in `ton_resale.go`.
3. **Per-item probing (backfill step 3, §6.9)**: not implemented (no
   live detail call behind custody). Consequently no absent-attempt
   state exists to project: loader `Attempts` is empty, so planner
   deferrals/incidents never fire in DB mode.
4. **Mint classification**: `PreviousIssued` is unprojected, so DB-mode
   gaps are all P2_BACKFILL; P1_MINT needs either projected previous
   supply or event-history derivation (libs/projector-owned).
5. **mrkt/portals/tonnel sweeps**: previous listings counted+excluded;
   no sources/diffs for those markets in this package yet.
6. **Planner interval API**: full-universe known sets need
   `libs/completeness` to accept intervals instead of expanding to
   `[]uint32` (outside this lane's ownership), or measured cap
   raises. Until then oversized snapshots fail loud by design.
7. **CI list**: `.github/workflows/ci.yml` `postgres-integration`
   enumerates DB-gated packages and needs `./services/scheduler`
   added (fresh DB per package, PG16) — that file is outside this
   lane's ownership; flagged for the integrator so the integration
   test runs on PG16 in CI instead of only when the env is set.
8. **Multi-append transaction**: if atomic batches are ever required,
   eventstore needs a bulk Append API (libs lane); today's groups are
   accounting bounds only.
