# Phase 1 scheduler loop + live TON enumeration — verification

Lane 2 of 5 (Round 3, `phase1-live-wiring`, uncommitted). Ownership
confined to `services/scheduler/**`, `libs/tonapi/**` and this
evidence doc. No live network calls in tests (httptest loopback
only), no local DB clusters, no heavy runs.

## 1. Continuous loop mode

`scheduler.RunLoop` (`services/scheduler/loop.go`) plus the cmd
`-loop` flag (`services/scheduler/cmd/scheduler/main.go`). The
legacy `scheduler.Run` now delegates to `RunLoop`, so both loop
paths share one engine; one-shot mode is unchanged.

| Aspect | Semantics |
|---|---|
| Activation | `-loop` (default off). `-interval <d>` sets cadence (default 30s in loop mode); legacy `-interval > 0` without `-loop` keeps the old ticker path's final-summary-only output. |
| Per tick | `SweepOnce`: snapshot load → `completeness.Compute` plan → bounded sweeps per plan (limiter, per-call timeout, page/item bounds) → sink. With `-db-snapshot` the loader is `PostgresSnapshotSource`, whose `Snapshot()` queries projected PostgreSQL fresh on every pass (no caching beyond `LastInfo`), so each tick reloads DB state. With `-db-sink`, events append durably via `eventstore` (exact re-deliveries dedupe there). |
| Pacing | Fixed-delay: wait happens after each pass, never ticker catch-up bursts. Success → `Interval` wait. |
| Pass failures | Pass-level errors (e.g. DB snapshot load) never return and never spin: exponential backoff `BackoffBase` (default = interval), ×2 per consecutive failure, capped at `BackoffMax` (default 5m); success resets. `-loop-backoff-base/-max` override. Per-task failures inside a successful pass surface in that pass's Report counts and the next pass runs at normal cadence. |
| Observability | Every pass reports through `OnPass`. In `-loop` cmd mode each pass prints exactly one counts-only JSON line to stdout (`passSummary`/`writePassSummary`): pass number, timestamps, gaps/deferred/work, skipped/incidents counts, task counts by status, events/sink/enumeration counts, and `error_kind` from `scheduler.PassErrorKind` (safe token; raw error text — which for DB errors can carry DSN-derived details — is never printed). No gift ids, slugs or payloads. |
| Shutdown | `signal.NotifyContext(SIGINT, SIGTERM)`. Cancellation returns `ctx.Err()` from `RunLoop`; cmd `-loop` maps graceful signal shutdown to exit 0, unless the last pass still reports a live-ton missing-endpoint / price-unavailable task (exit 3). One-shot and legacy `-interval` exit mapping unchanged. |
| telegram-live | Still refused outright (usage exit) before any DB/source contact, including with `-loop`. |

Final summary after a loop stop: `out.loop = {passes, graceful}`;
sink tallies are cumulative across passes in loop mode (per-pass
lines are per-pass). Without `-db-sink`, loop mode accumulates
events in the in-memory sink for the process lifetime — use
`-db-sink` for long-running loops.

## 2. TON live enumeration status

| Question | Status | Evidence / mechanism |
|---|---|---|
| Enumeration real? | **Yes, when configured.** `LiveTONSource.TONEnumerationPage` fetches one bounded page via `libs/tonapi.Client.CaptureCollectionItemsPage` (`GET /v2/nfts/collections/{collection}/items`, offset/limit ≤ 100) for a mapped gift and returns a scheduler-shaped `TONEnumerationPage` (gift, collection, offset/limit, items = NFT address + int64 index-or-null, total, has_more/next_offset, observed_at). `TONEnumerate` paginates with hard page/item bounds; termination follows short-page exhaustion only (provider total recorded, never trusted); non-advancing cursors fail closed; duplicate addresses/indexes across pages fail closed. Within-page foreign/duplicate rejection is inherited from `tonapi.DecodeCollectionItemsPage`; owner/preview/metadata are never decoded (poison-field tests). Fetches go through the shared limiter + per-call timeout (`limitedTONEnumerationSource`). |
| Prices? | **Unavailable — no fabricated prices.** Searched in-repo recorded TonAPI fixtures for a sale/price field in the item shape: `tests/recorded/ton-nft-comparison/2026-12-05-ChillFlame-337.json` (tonapi_nft item: address/collection/index/hashes only), `tests/recorded/tonapi-onchain-share/2026-12-11-chillflame.json` (counts only), `tests/recorded/tonapi-nft-getter/2026-12-05-ChillFlame-337.json` (getter index/collection only) — none carries `sale`/`price`/`full_price`/`resale`/`price_native` (asserted by `TestRecordedTonAPIFixturesCarryNoPriceEvidence`). The toncenter fixprice fixture's `full_price_native: "0"` is a different provider/shape (single-contract getter, completed sale) and proves no TonAPI enumeration price; toncenter asserts no unit for `IndexedSale.FullPrice`. Therefore `TONEnumerationPage` has no price field at all, enumeration tasks carry explicit `PriceAvailable=false`, and price-bearing sweeps fail closed with `ErrResalePriceUnavailable` (statically, before any fetch). `sources.Listing.Validate` requires a positive price and `listingdiff` validates every listing, so membership facts cannot become listings: enumeration sweeps surface counts (`Observed`/`EnumerationObserved`, `Report.EnumerationObserved`) and emit **zero** events — never `listing.created`. |
| Index → num/slug? | **Never.** The provider int64 index is preserved as a decimal string or null. Recorded evidence: TonAPI index of ChillFlame-337 is `-3824455680331982542`, not a gift num. No slug is constructed from an address or index. |
| Collection → gift_id mapping | **Explicit configuration only.** `-ton-collection-map <file>` (closed JSON array of `{gift_id, collection_address}` raw canonical addresses, duplicates/unknown fields rejected) or `LOCHIN_TON_COLLECTION_MAP_JSON`. No slug-prefix derivation is implemented and no gift is ever guessed from an address: entries are operator-supplied observed associations (plan 6.3.2). Unmapped gifts are **skipped with reason**: task status `skipped`, `Error=ErrCollectionUnmapped`, `Report.EnumerationSkipped` counted, zero fetches, and the skip does not park the shared limiter as a fetch failure. |
| Exit-3 blanket replaced? | **Only to the extent enumeration is real.** Configured (`-tonapi-credentials` external file, provider-bound via `sources.ReadExternalProviderKey`, or `LOCHIN_TONAPI_CREDENTIALS_FILE`) + mapping: enumeration tasks run and exit 0 with counts. Not configured: legacy zero-value path preserved exactly (per-task `ErrLiveEndpointMissing`, exit 3, no network) — existing tests unchanged. Price-bearing `-ton-prices-required` (cmd) / `LiveTONSource.TONPage` (library): mapped → `ErrResalePriceUnavailable`, exit 3 with `resale_price_unavailable` detail; unmapped → `ErrCollectionUnmapped`. |
| Credentials | External file only (`-tonapi-credentials` / `LOCHIN_TONAPI_CREDENTIALS_FILE`); key never printed (tonapi client redacts; cmd usage errors are generic). Production origin pinned: `tonapi.NewClient` always uses `https://tonapi.io`. The new `NewClientWithLoopbackBaseURL` is loopback-http-only (rejects userinfo/path/query/non-loopback) and exists solely so the real capture/decode path can be tested against httptest with no live network. `libs/tonapi` change is limited to the configurable base URL used by both capture methods. |

Scheduler integration: `Deps.TONEnumeration` (when set) replaces
the price-bearing TON sweep for in-plan or previously-active
collections. `Deps.TON` price-bearing behavior (fixture sources,
`IndexedSaleToListing`, `TONSweep`) is unchanged.

## 3. Tests (all loopback/fake; no live network, no DB)

Targeted suites (pass):

```
go vet ./services/scheduler/... ./libs/tonapi/...
go test ./services/scheduler/... ./libs/tonapi/ -count=1
go test ./...   # full suite, all packages ok (see note)
```

New coverage:

- Loop (`services/scheduler/loop_test.go`): fake-sleep interval
  scheduling (waits only between passes); exponential backoff
  100ms → 200ms → 250ms cap → success reset to interval;
  shutdown during wait and during pass; validation;
  `PassErrorKind` never leaks raw secret text. Existing
  `TestRunLoopStopsOnCancel` still passes via the `Run` delegation.
- TON enumeration (`services/scheduler/ton_live_test.go`):
  httptest recorded-shape server + real `tonapi` client —
  pagination to short-page termination, null index preserved,
  poison owner/preview/metadata/sale fields absent from output;
  page/item bounds stop partial with `Complete=false`;
  `SweepOnce` enumeration task counts with zero sink events and
  explicit `price_available:false`; unmapped skip (no fetch,
  limiter not parked); price-bearing `TONPage`/sweep fails
  `ErrResalePriceUnavailable` with zero fetches/events;
  foreign-collection and within-page duplicate rejection inherited
  from tonapi decode (`COLLECTION_ITEMS_DECODE_UNAVAILABLE`),
  cross-page duplicate rejected by `TONEnumerate`; mapping
  validation/JSON closure; recorded-fixture no-price evidence;
  zero-value source still `ErrLiveEndpointMissing`.
- Cmd (`services/scheduler/cmd/scheduler/loop_test.go`): pass
  summary is one counts-only JSON line (no gift ids/slugs/raw
  errors); `-loop` validation refusals return before looping
  (telegram-live, negative interval, backoff max < base,
  prices-required outside live-ton); price-required live-ton
  exit 3 with synthetic external credentials and zero events
  (short-circuits before any fetch — no network); mapping
  without credentials stays legacy exit 3; invalid mapping is a
  usage error.
- TonAPI (`libs/tonapi/client_loopback_test.go`): loopback
  constructor rejects non-loopback/userinfo/path/query origins
  and bad keys; production origin unchanged; real client captures
  a recorded-shape page from an httptest server with poison
  fields omitted.

Limiter/fake-clock helpers reuse the existing scheduler test
fakes. Pre-existing scheduler and tonapi suites pass unchanged
(one-shot replay/ton-fixture modes, DB sink/snapshot tests,
tonapi decode/client tests).

Full `go test ./...` passed at time of writing, including
concurrent lanes' packages present in-tree (gateway typesense,
fx-ingest). Those lanes' uncommitted files were not touched.

## 4. Limitations / not claimed

- No live TonAPI enumeration was run in this lane (owner
  directive: no live network in tests). The configured path is
  proven against httptest with the real client and decoder;
  a live smoke remains the existing opt-in tonapi test pattern.
- Cmd `-loop` end-to-end signal handling is covered at the
  `RunLoop` level (fake sleep/cancel) plus cmd flag/summary
  units; no test sends a real OS signal to the cmd process.
- Loop + DB mode per-pass reload is structural
  (`SweepOnce` → `Snapshot()` per pass over the shared pool);
  no DB was available or used in this lane, so no DB-backed loop
  pass is claimed here (DB snapshot/sink behavior itself was
  proven in Round 2).
- Race detector not run (Windows host; AGENTS.md reserves it for
  Linux).
- Resale prices, sale contracts and per-item slug/num resolution
  from chain data remain future work gated on new evidenced
  shapes; enumeration intentionally emits no listing events and
  does not advance coverage denominators.
