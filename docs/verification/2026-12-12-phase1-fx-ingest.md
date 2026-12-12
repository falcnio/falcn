# Phase 1 Round-3 Lane 4 evidence — FX ingest (tick writer)

Scope: `services/fx-ingest/**` (new package + `cmd/fx-ingest` binary +
tests) and this doc. Nothing committed. `libs/money`, `libs/projector`,
the gateway, migrations and shared docs were read/consumed, not edited.
Per the owner directive for this lane: **no live network calls, no
local DB clusters, no server run** — the DB writer test is env-gated
and skipped locally (below), and the server sequence in §5 is proposed,
not executed.

The service is code-complete and live-feed-agnostic: it turns observed
ticks from a file replay or from sidecar HTTP endpoints into one median
tick per `(currency, observed_at)` in `fx_ticks` (migration 006),
consuming `libs/money` (`FxRate`/`NewFxRate`, per-major-unit micro
semantics, `FxFreshnessTTL`) exactly as-is. Missing, insufficient or
disagreeing observations are skipped and counted — never fabricated
into a rate (AGENTS.md).

## 1. Files

| File | Lines | Purpose |
|---|---:|---|
| `services/fx-ingest/fxingest.go` | 211 | `Tick` (= `money.FxRate`), `FeedSource` interface, the one tick wire shape, error kinds |
| `services/fx-ingest/aggregate.go` | 287 | bucketing, median, outlier/disagreement policy, counts-only stats |
| `services/fx-ingest/filefeed.go` | 185 | JSON-lines replay feed + per-line parser |
| `services/fx-ingest/httpfeed.go` | 337 | bounded HTTP tick-array feed(s), env URL/auth parsing, multi-feed merge |
| `services/fx-ingest/writer.go` | 160 | `database/sql`+`lib/pq` writer (already in `go.mod`, no new deps), DSN handling |
| `services/fx-ingest/service.go` | 190 | one-cycle runner, dry-run printing, 1s loop with graceful shutdown |
| `services/fx-ingest/cmd/fx-ingest/main.go` | 196 | CLI/env wiring, exit codes 0/1/2 |
| `services/fx-ingest/*_test.go`, `cmd/fx-ingest/main_test.go` | ~1220 | 31 test functions (+ subtests); see §6 |

## 2. Feed contract

One explicit shape everywhere (file lines and HTTP array elements):

```json
{"currency":"GRAM","usd_micro_per_major_unit":"1950000","observed_at":"2026-12-12T12:00:00Z","source":"feed-a"}
```

- `currency`: `GRAM`|`STARS` (the `TON` alias and case are canonicalized
  by `money.NewFxRate`, per §7.3; USD/unknown rejected — USD needs no feed).
- `usd_micro_per_major_unit`: a JSON **string** of canonical positive
  digits ≤38 (a JSON number fails the string field), USD micro-dollars
  per one **major** unit — `libs/money/fx.go` semantics, consumed as-is.
- `observed_at`: RFC 3339 with timezone; normalized to UTC at
  microsecond resolution (the `fx_ticks` TIMESTAMPTZ domain).
- `source`: slug ≤128 chars from `[A-Za-z0-9._:-]`; it is the feed's
  independence identity for median counting.
- Unknown fields and trailing data are rejected (fail-closed).

### File feed (recorded/replay path)

`FileFeedSource` (path from `-file` / `FX_FEED_FILE`) re-reads a
JSON-lines file per fetch; per-line size cap 1 MiB. **Failure policy:
per-line fail-closed** — a malformed line (bad JSON, number rate, USD,
padded rate, timezone-less timestamp, bad slug, unknown field,
oversized) is counted in `LineStats.Rejected` and skipped; valid
lines around it are accepted. Rationale: a sealed replay log with a
corrupt tail must not lose the valid hours before it, and a bad line
can never become a tick. An I/O error or missing file fails the whole
fetch. `-once` is the intended replay mode; `-loop` re-reads the file
each cycle (safe: writes are idempotent conflicts, counted).

### HTTP feed(s) (sidecar path — no provider hardcoded)

`HTTPFeedSource` per URL from `FX_FEED_URLS` (comma-separated, env
only), merged concurrently by `MultiFeedSource`. **Only the tick-array
shape above is accepted**; object dialects such as `{"rates":{…}}`
are rejected — deployed sidecars (or a future `FeedSource` impl) must
adapt any real provider payload into tick objects, because no provider
is approved or recorded yet (fx-groundwork doc, "Live feed: missing
pieces"). No public FX API URL appears anywhere in the code.

Bounds, all fail-closed: per-feed timeout (default 2s, plan §11 SLO
"FX feeds ≤2s", L1510 — also the fetch context deadline), response cap
(default 1 MiB, max 16 MiB), **no redirects** (forced
`ErrUseLastResponse` even for an injected client; any 3xx is an error),
non-200 is an error whose body is never surfaced, URL validation
rejects non-http(s), missing host, fragment, and userinfo (credentials
never in URLs). Optional credentials come only from
`FX_FEED_AUTH_HEADER`/`FX_FEED_AUTH_VALUE` (both or neither; value
never logged or embedded in errors — errors carry `ErrorKind` tokens
only: `feed_redirect`, `feed_status`, `feed_too_large`,
`feed_invalid`, `feed_timeout`, `feed_fetch`, …).
**Failure policy: whole-snapshot rejection** — one bad element rejects
that feed's whole snapshot (a snapshot is one upstream statement of
contract, unlike a replay log), but other feeds still proceeding is
the §6.11 fallback (below). `ParseFeedURLs` rejects empty/duplicate
entries; duplicates are not independent feeds. Startup requires
`len(URLs) >= effective min-sources` (≥2 in median mode, §6.7).

`MultiFeedSource` partial failure (§6.11 "fall back to the remaining
feeds"): successful feeds' ticks are used, failures logged counts-only
(feed index + kind). Only all-feeds-down fails the fetch.

## 3. Aggregation decisions (plan refs)

Plan anchors: §6.7 (L536) "Median of at least two independent feeds; a
feed deviating more than 5% from the median is dropped for that tick.
One tick per second"; §6.11 (L619) FX failure: "fall back to the
remaining feeds; freeze USD values after 5 min" (`usd_stale`); §7.3
(L641–646) money units; §7.4 was checked — it defines derived fields
and sets no FX aggregation rule. Freshness itself stays where
`libs/money` put it: ticks are written whenever observed (including
historical replays, which the projector needs at event time), and
`ConvertToUsdMicro`/`FxFreshnessTTL` (5 min) decide usability at use.

1. **Bucketing: exact instant.** Ticks group by `(currency,
   observed_at)` at microsecond/UTC resolution — the `fx_ticks` PK.
   Same instant in different timezones merges; instants ≥1µs apart
   never merge (no fuzzy window fabricating simultaneity). Consequence
   for integrators: sidecars must emit **aligned** `observed_at`
   values for the same observation (their agreed convention, e.g.
   second-floored); unaligned feeds show up honestly as
   `insufficient_sources`, not as a silently merged average.
2. **Independence = distinct `source` slugs.** Identical re-deliveries
   from one source collapse (counted); one source reporting two
   different rates for a bucket makes it contested and skipped whole
   (counted) — it cannot vote in a median it contradicts itself on.
   Two endpoints claiming one slug count once.
3. **Minimum sources: 2 by default** (§6.7). `-allow-single-source`
   sets 1 explicitly, logs a loud one-time warning
   (`fx-ingest single-source mode…`), and conflicts with an explicit
   contradictory `-min-sources`.
4. **Median: lower median.** Odd n → middle rate; even n → element
   `(n-1)/2`. Chosen over mean-of-two-middles because it is always a
   rate some feed actually reported; a mean would fabricate an
   unobserved value and need its own rounding rule. Deterministic
   under replay (output sorted by currency, then time).
5. **Outlier trimming (plan §6.7, 5%):** with ≥3 sources, drop feeds
   deviating from the initial median by >5% (`-outlier-bps`, default
   500; 0 disables), exact integer comparison. Never with <3 sources,
   where "the outlier" is undefined. If trimming drops a bucket below
   min-sources it is skipped as insufficient.
6. **Disagreement guard (provisional, lane brief):** after trimming,
   if `(max−min)` relative to the lowest retained rate exceeds 1%
   (`-disagreement-bps`, default 100) the bucket is skipped and
   counted as a disagreement: `(max−min)*10000 > min*bps`, exact
   `big.Int`, boundary (exactly 1%) passes. This is stricter than the
   plan's 5% line deliberately: with two feeds there is no majority
   to trust, and a >1% gap is not a median but a coin flip. The plan
   states no whole-bucket disagreement percentage; both thresholds
   are flags, revisitable with live-feed evidence.
7. **Provenance:** written `source` is `median:a+b` (sorted distinct
   retained slugs) for ≥2 contributors, else the sole slug. All
   inputs are re-validated through `money.NewFxRate` defensively
   (exported fields may be hand-built); invalid inputs are counted
   and excluded, never normalized by guessing.

## 4. Writer, runner, CLI

- **Writer:** one transaction per fetch cycle,
  `INSERT … ON CONFLICT DO NOTHING` against the `(currency,
  observed_at)` PK (migration 006) — replays/overlaps conflict-and-skip,
  never update. RowsAffected distinguishes written vs conflicts. Ticks
  are re-validated pre-transaction; one invalid tick fails the batch
  atomically. Go `database/sql` + `lib/pq` (already required; `go.mod`
  unchanged). DSN only from `LOCHIN_DATABASE_URL`, fail-loud when
  unset (outside `-dry-run`); ping errors are DSN-free
  (`database_unreachable`), mirroring `services/scheduler`'s pattern.
- **Runner:** `RunOnce` = fetch → aggregate → write (or, dry-run,
  print would-write ticks as JSON lines with the median applied).
  `Run` loops immediately then every `-interval` (default 1s per
  §6.7, clamped to ≥1s), logs a failed cycle by kind and continues
  (§6.11 recovery; `-once` is the mode that exits on failure), and
  returns nil on SIGINT/SIGTERM. Logs are counts-only JSON on stderr:
  fetched/buckets/written/would-write/conflicts/insufficient/
  disagreements/outliers/invalid — no rates, sources, URLs or DSNs.
- **CLI:** `-once` (default) | `-loop`, `-interval`, `-source=file|http`
  (default resolved: `-file`/`FX_FEED_FILE` → file, else
  `FX_FEED_URLS` → http), `-file`, `-min-sources`,
  `-allow-single-source`, `-disagreement-bps`, `-outlier-bps`,
  `-http-timeout`, `-http-max-bytes`, `-dry-run`. Exit 0 ok / 1
  operational / 2 usage-config.

## 5. Server invocation sequence (proposed — NOT executed in this lane)

On the `lochin-testing` server (`ops/server-testing.md`; allow-listed
source sync, secrets server-side only, loopback ports):

```sh
cd /home/ubuntu/lochin-testing
# 1. Migrations (idempotent) on the isolated compose database, with a
#    server-side LOCHIN_DATABASE_URL supplied outside version control:
LOCHIN_DATABASE_URL='<server-side DSN>' \
  go run ./services/migrate/cmd/migrate -dir ops/postgres

# 2. Replay dry-run first: inspect the would-write median JSON lines.
#    No DSN needed.
go run ./services/fx-ingest/cmd/fx-ingest \
  -source=file -file=/path/to/recorded-ticks.jsonl -once -dry-run

# 3. Real replay write (sealed recording: prefer -once over -loop).
LOCHIN_DATABASE_URL='<server-side DSN>' \
  go run ./services/fx-ingest/cmd/fx-ingest \
  -source=file -file=/path/to/recorded-ticks.jsonl -once
#    Re-running step 3 is safe: identical keys report as conflicts.

# 4. DB writer proof on a disposable migrated database:
LOCHIN_TEST_DATABASE_URL='<disposable test DSN>' \
  go test ./services/fx-ingest/... -run TestInsertTicksAgainstTestDB -count=1 -v

# 5. Loop mode (file re-read each 1s cycle, or HTTP once approved):
LOCHIN_DATABASE_URL='<server-side DSN>' FX_FEED_FILE=/path/to/ticks.jsonl \
  go run ./services/fx-ingest/cmd/fx-ingest -loop -interval=1s
```

HTTP mode, only after provider/sidecar approval (§7):

```sh
FX_FEED_URLS='https://<sidecar-a>/fx,https://<sidecar-b>/fx' \
FX_FEED_AUTH_HEADER='<header name>' FX_FEED_AUTH_VALUE='<secret, server-side only>' \
LOCHIN_DATABASE_URL='<server-side DSN>' \
  go run ./services/fx-ingest/cmd/fx-ingest -source=http -loop -interval=1s
```

## 6. Verification (this environment, 2026-12-12)

Owner constraints honoured: no live network (HTTP tests use
`httptest` loopback only), no local DB cluster, no race-detector run
(AGENTS.md asks for race on Linux; that remains for the server/CI run),
no server execution.

- `gofmt -l services/fx-ingest` — clean.
- `go vet ./services/fx-ingest/...` — clean.
- `go test ./services/fx-ingest/... -count=1` — PASS (both packages).
  Coverage: median/disagreement/outlier/duplicate-source/bucketing/
  invalid-input tables incl. exact-1% and 30-digit boundaries and
  lower-median-for-even; JSON-lines per-line rejection counting,
  oversized lines, CRLF, no-trailing-newline; HTTP auth-header
  delivery, redirect refusal, status, size cap, timeout kind,
  whole-snapshot invalid payloads (`{"rates":…}`, null, trailing
  data), URL/auth env parsing, multi-feed partial failure with
  kind-only logging, min-feeds enforcement; runner write/dry-run
  (exact output line), single-source one-time warning, interval
  clamp, loop graceful shutdown and continue-after-failure; CLI
  dry-run file/env resolution, usage/config exit 2s, missing-DSN
  fail-loud, unreachable-DSN exit 1 with no DSN fragments in logs;
  DSN env helpers with a malformed-DSN no-leak test.
- `go test ./... -count=1` — PASS (all packages, final run; other
  lanes were editing the tree concurrently — their files are not
  part of this lane and no failure was observed in the final run).
- `go test ./services/fx-ingest/... -run TestInsertTicksAgainstTestDB -v`
  — `SKIP: LOCHIN_TEST_DATABASE_URL not set`, as designed. The
  env-gated test (insert 2 ticks → written=2, replay → 2 conflicts,
  read-back, invalid-batch atomicity, pre-006 self-skip) compiled
  and skipped; it has **not** run against a real database.

## 7. Remaining approvals / integration (not this lane)

- **Provider selection (§6.7):** ≥2 independent Gram/USD feeds (and
  their sidecar adaptation into the tick-array contract, aligned
  `observed_at` convention, unique source slugs) still need approval
  and credentials; nothing here calls a public FX API.
- **Stars/USD:** the plan's versioned rate table (⚠️ defaulting to
  Telegram's published rates) is unconfirmed. This writer can store
  STARS ticks through the same path, but a sidecar must re-observe
  the versioned rate as ticks at least every `FxFreshnessTTL` (5 min)
  or converted Stars USD stays NULL (fx-groundwork consequence).
- **`/v1/fx` endpoint** (§11.2 meta `GET /v1/fx`, plan L1334): not
  built here; neither are live-listing recomputation (10s / >0.1%,
  §6.7) or `usd_stale` surfacing (§6.11) — gateway/projector concerns
  that consume these ticks.
- **Retention:** 1 tick/sec/currency grows `fx_ticks` (~172k rows/day
  for both currencies); prune/rollup policy is an open operational
  decision, not addressed here.
- **CI:** `.github/workflows/ci.yml`'s `postgres-integration` job
  lists DB-gated packages explicitly (~L118) and does not yet include
  `./services/fx-ingest`; the integrating lane should add it so
  `TestInsertTicksAgainstTestDB` actually executes in CI. (Shared
  file — deliberately not edited by this lane.)
- **Race detector / server run:** pending the Linux server sequence
  in §5 (race on Linux per AGENTS.md, plus the dry-run → `-once`
  replay proof on the isolated compose database).
