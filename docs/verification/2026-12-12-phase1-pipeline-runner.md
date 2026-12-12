# Phase 1 pipeline runner — verification (Lane 1, 2026-12-12)

Scope: build the missing production assembly for the Postgres event log
→ projector pipeline on branch `phase0-engineering-completion`
(uncommitted, in-tree, on top of PR #22; no commits touched). Plan refs
reread: §5.2/§5.3 (projector/normalizer components), §7.7 (event
catalog), §12.2 (total order by `seq`), §20.1 Phase 1. Ownership kept:
only `services/projector/**` and this file. `libs/projector`,
`libs/eventstore`, the gateway and shared docs were not edited by this
lane (other lanes' concurrent in-tree edits are noted under Evidence).

## What was built

| File | Contents |
|---|---|
| `services/projector/runner.go` | `Runner` loop, `DBPeeker`, env `Config`, `ErrorKind`, `ApplyUntilDrained` |
| `services/projector/replay.go` | Fixture loading/planning (`LoadPlan`) and execution (`Replay`) through normalize → `eventstore.Append` → projector `Apply` |
| `services/projector/runner_test.go` | Loop/backoff/config/log-safety unit tests with fakes |
| `services/projector/replay_test.go` | Synthetic + real recorded-fixture planning tests, fail-closed cases, fake-store execution |
| `services/projector/integration_test.go` | Env-gated (`LOCHIN_TEST_DATABASE_URL`) real-DB replay proof for CI |
| `services/projector/cmd/projector/main.go` | Binary: loop mode, `-once` drain, `-replay` (+`-dry-run`, `-mint-origin`) |

Contracts used unchanged: `eventstore.Store.Append(ctx, event, now)`
and `libs/projector.Projector.Apply(ctx, limit) (applied, skipped, err)`.
Lane 2's concurrent in-tree projector work keeps that `Apply` signature
(adding `ApplyDetailed` alongside); this runner deliberately calls only
`Apply`, so quarantine/pending internals stay behind the existing API.

Runner behaviour: peek pending count after the `catalog-items` v1
checkpoint (small read query in this package — `libs/eventstore` has no
batch-after-checkpoint read; the checkpoint SQL literals follow the
existing snapshotstats/gateway precedent and are observability-only),
apply one bounded batch (`LOCHIN_PROJECTOR_BATCH_SIZE`, default 500,
max 5000), repeat immediately while batches are non-empty, poll-sleep
when idle, exponential backoff (500 ms → 30 s cap by env) on peek/apply
errors, graceful `signal.NotifyContext` shutdown returning cleanly.
Structured JSON logs carry counts/sequence numbers and a log-safe
`error_kind` token only (SQLSTATE class or `operation_failed`) — never
payload contents, never the DSN, never raw driver error text (unit test
proves a sentinel in a fake error does not reach the logs). The runner
never skips ahead on its own and never writes projection state itself.

Replay behaviour: deterministic (sorted paths, fixture observation
times as the clock, no wall-clock ingestion times). Telegram bundles
(`tests/recorded/telegram`, tg-ingest adapter `observation` DTOs,
strict-decoded) become `catalog.collection_added` per collection and
`item.minted` per gift via `libs/normalize`; duplicate observations of
the same fact plan once and deduplicate in the store on re-runs.
Toncenter bundles (`tests/recorded/toncenter`) are counted and skipped
with reason codes (below). Value-info records are counted unsupported
(no normalize family exists). Unknown datasets/methods/fields,
oversized files and invalid observations fail the plan closed.

## How to run

```sh
# Runner (requires the DSN; fails loud with exit 2 without it)
LOCHIN_DATABASE_URL='postgres://…' go run ./services/projector/cmd/projector
# One-shot drain, then exit
LOCHIN_DATABASE_URL='postgres://…' go run ./services/projector/cmd/projector -once
# Offline dry-run plan over the real recorded fixtures (no DB needed)
go run ./services/projector/cmd/projector -replay tests/recorded/telegram -replay tests/recorded/toncenter -dry-run
# Full replay against a migrated disposable database
LOCHIN_DATABASE_URL='postgres://…' go run ./services/projector/cmd/projector -replay tests/recorded/telegram -replay tests/recorded/toncenter
```

Tuning env (all optional, validated, never the DSN in logs):
`LOCHIN_PROJECTOR_BATCH_SIZE`, `LOCHIN_PROJECTOR_POLL_INTERVAL`,
`LOCHIN_PROJECTOR_BACKOFF_INITIAL`, `LOCHIN_PROJECTOR_BACKOFF_MAX`
(durations via `time.ParseDuration`).

## Evidence (this host, Windows, Go 1.26.12, 2026-12-12)

No database DSN exists on this host (verified:
`LOCHIN_DATABASE_URL set: False`, `LOCHIN_TEST_DATABASE_URL set: False`),
so no live/DB run is claimed. Offline parts were executed for real:

- `go vet ./services/projector/...` — clean (no output).
- `go test -count=1 ./services/projector/...` —
  `ok github.com/lochin-app/lochin/services/projector` (unit tests pass;
  DB integration test reports `SKIP: LOCHIN_TEST_DATABASE_URL not set`).
  Coverage of behaviour: batch drain + idle polling, peek-zero skipping
  Apply, peek/apply backoff doubling/capping/resetting after success,
  prompt cancellation during a real 1 h poll sleep, SQLSTATE
  classification without leaking sentinel text, env parsing/defaults/
  failures (including missing DSN under validation), synthetic plan
  counts, real-fixture plan counts (151 unique collections, 2 minted
  gifts, 153 unique events), fail-closed loading, and fake-store
  replay ordering/dedupe/error propagation.
- Dry-run over the real recorded dirs (exit 0), exact first log line:

  ```json
  {"msg":"replay dry-run plan","dry_run":true,"now":"2026-12-03T13:17:20Z","files":5,"planned_events":153,"events_appended":0,"events_deduped":0,"projector_applied":0,"projector_skipped":0,"duplicate_observations":153,"unsupported_records":1,"burned_gifts":0,"ton_bundles":3,"ton_skipped":3,"mint_origin_assumed":4,"events_by_type":{"catalog.collection_added":151,"item.minted":2}}
  ```

  with three `replay ton bundle skipped` lines: the two checked bundles
  carry `["wallet_facts_unavailable_in_recorded_bundle"]`; the unchecked
  bundle carries `["facts_unavailable","execution_emulation_unavailable","wallet_facts_unavailable_in_recorded_bundle"]`.
- Fail-loud without DSN (each exit 2, DSN never printed): runner mode,
  `-once`, and non-dry-run replay all log
  `{"level":"ERROR","msg":"projector requires LOCHIN_DATABASE_URL","error_kind":"operation_failed"}` (replay: `replay requires…`).
- Bogus DSN (`127.0.0.1:1`) replay: exit 1,
  `replay database unreachable` — no fabricated success.
- Runner against the same bogus DSN for ~4 s: startup probe warned,
  then `projector peek failed; backing off` at
  `backoff_ms` 500 → 1000 → 2000 → 4000 with counts/kind only.
- Full suite: `go test -count=1 ./...` passes for every package except
  `services/api-gateway`, which fails in this shared tree with
  `TestItemsHandlersWithFakeSource … search: 400 … "USD price sort is unavailable: no USD price basis is projected."`
  (and transiently, mid-edit by its owning lane, `undefined: currencyIDByName`).
  Evidence this is not this lane: `git status` shows
  `services/api-gateway/items_db.go`, `items_search.go`,
  `items_search_db.go` modified in-tree by a concurrent lane; this lane
  added files only under `services/projector/`. Re-run
  `go test -count=1 ./...` at integration once that lane lands; the
  race detector could not run on this Windows host (no cgo compiler),
  as recorded in prior checkpoints.

## What Lane 4 CI must still run (real DB proof)

Against a fresh disposable Postgres with migrations applied (001–004;
Lane 4's 005 is additive for this chain):

```sh
LOCHIN_TEST_DATABASE_URL='postgres://…' go test -count=1 -run TestReplayRecordedFixturesAgainstTestDB ./services/projector/
LOCHIN_DATABASE_URL='postgres://…' go run ./services/projector/cmd/projector -replay tests/recorded/telegram -replay tests/recorded/toncenter
```

The gated integration test asserts the full chain: 153 planned/appended
(151 `catalog.collection_added` + 2 `item.minted`), 153 applied/0
skipped, 151 projected collections, items `ChillFlame-151908` and
`ChillFlame-337` present, Toncenter bundles skipped (3), value-info
unsupported (1); a second replay deduplicates all 153 appends and
applies 0; the peeker then reports pending 0 / lag 0. It also exercises
`ApplyUntilDrained`, the runner loop's drain path; the long-running
loop itself still wants one supervised run against a seeded DB in CI.

## Honest limitations / still open

- No live DB run happened in this lane (no DSN on the host); the
  integration test above is structured for Lane 4's Postgres job and
  was skipped, not passed, locally.
- Recorded Toncenter bundles produce **no** `item.owner_changed`
  events: they are asset-facts-only projections that deliberately
  retain no wallets (their README), and the unchecked bundle also lacks
  finality/emulation evidence. Building owner events honestly needs a
  wallet-carrying typed observation source; none was invented here.
- Recorded catalog `availability_total` is not emitted as
  `catalog.supply_changed`: a single snapshot has no prior observation,
  and availability stock must never become issued supply. Supply
  projection needs a second snapshot/poller diff (future lane).
- Mint origin: recorded gift DTOs carry `crafted` but no
  auction-vs-upgrade origin. Crafted gifts replay as `craft`
  (preserving the fact); non-crafted gifts use the operator's
  `-mint-origin` flag (default `upgrade`), counted as
  `mint_origin_assumed` (4 observations on the real dirs).
- Value-info records remain unsupported (no normalize family yet).
- SIGTERM delivery itself was not exercised on Windows (process kill
  was used); context-cancellation behaviour is unit-tested and the
  wiring follows the gateway's `signal.NotifyContext` pattern.
- `live_ingestion` remains `false`; this lane adds no live poller and
  flips no status flags, and the gateway is untouched.
- Poison-event handling lives in `libs/projector` (Lane 2 quarantine
  behind `Apply`); this runner only backs off on errors and never
  advances a checkpoint itself.
