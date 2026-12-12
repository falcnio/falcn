# Phase 1 scheduler core — verification (Lane 5, 2026-12-12)

Branch `phase0-engineering-completion` (PR #22 untouched). All work is
uncommitted in-tree under `services/scheduler/**` plus this document.
No library, gateway, projector, eventstore, tg-ingest, or shared-doc
files were edited; the pure cores are consumed through public APIs only.

## What was built

Persistent scheduler core wiring the pure planners to bounded sources:

- `services/scheduler/scheduler.go` — pass loop (`SweepOnce`, `Run`),
  `SnapshotSource` + `StaticSnapshot`/`LoadFileSnapshot` fixture inputs,
  `EventSink` + `MemorySink`, bounded `Config`, per-pass `Report`.
- `services/scheduler/limiter.go` — token-bucket start-rate limiter
  (configured cap, default 1 rps per Spike A / plan 6.2.2+6.10) with
  exponential-backoff parking on failures and full provider
  `Retry-After` parking for Toncenter 429s. No retry inside a sweep.
- `services/scheduler/telegram_replay.go` — `ReplaySource`
  (`resalepoll.Source`) over sanitized tg-ingest fixture pages in the
  `normalize_listing` output shape; strict JSON (unknown fields such as
  sender/message/bidder are rejected, never persisted).
- `services/scheduler/ton_resale.go` — `TONSource` paged boundary,
  `FixtureTONSource` (recorded-fixture-backed), fail-closed
  `LiveTONSource`, `IndexedSaleToListing` single-sale mapper,
  `TONSweep` (listingdiff-based, same partial=no-removals semantics).
- `services/scheduler/cmd/scheduler/main.go` — modes `replay`
  (default), `ton-fixture`, `live-ton`; `telegram-live` is refused
  outright. Single pass by default, `-interval` loops until signal.
  Exit codes: 0 ok, 1 pass error, 2 usage/input, 3 live endpoint missing.
- `services/scheduler/testdata/{telegram,ton}-listings.json` — synthetic
  fixture pages in normalized listing shape (labeled synthetic; prices
  are test values, not recorded market facts).

## Loop architecture

```
SnapshotSource.Snapshot()                      (fixture/file now; DB later)
  -> completeness.Compute(now, collections, attempts, MaxWorkPerPass)
       P1_MINT before P2_BACKFILL; null Issued -> skipped
       (denominator_unavailable), gaps counted only where known
  -> per gift (plan order, then previous-only sorted):
       telegram sweep via resalepoll.Sweep   (market=telegram only)
       TON sweep via TONSweep -> listingdiff.Diff (getgems/fragment)
       each page: Limiter.Wait -> per-call timeout ctx -> source
                  -> page<=limit, total<=MaxItemsPerSweep else fail closed
  -> events (unsequenced; Lane 1 sequencer owns Seq) -> EventSink.Emit
  -> Report{plan channels verbatim, per-task status/pages/observed/events}
```

`Run` ticks every `LoopInterval` (default 30s), reports per-pass
errors and continues, accumulates no cross-pass state itself.

Plan gaps become batched per-collection resale fetches (backfill step 2,
plan 6.9) in planner priority order. Per-item `getUniqueStarGift(slug)`
probing (step 3) is **not** implemented: it needs the live MTProto
detail call, gated on deployed session custody. Undiscovered gaps
remain gaps for the next pass; nothing is marked known without evidence.

## Adapters: live-capable vs replay-only

| Adapter | Status | Exact missing piece |
|---|---|---|
| Telegram replay (`ReplaySource`) | **Replay-only, works offline end-to-end** | Live MTProto polling gated on deployed session custody (PR #22 hardened custody; no live session exists). No auth attempted, no session persisted. |
| TON fixture (`FixtureTONSource`) | **Fixture-backed, works offline** | Same paged-endpoint gap as live (below); fixture pages are synthetic testdata. |
| TON live (`LiveTONSource`) | **Fail-closed stub, no network** | `libs/toncenter` exposes only single-binding reads: `CaptureSale` (one `/api/v3/nft/sales?address=` row, exact contract+NFT match), `CaptureFixPriceGetter` (one account getter), `CaptureAuction`, `CaptureGetgemsAuctionGetter`, `CaptureTelemint`. Missing: (1) exported bounded paged resale query by collection/NFT with limit+offset, (2) collection-address → gift_id mapping, (3) approval to read `IndexedSale.FullPrice` as GRAM nano (toncenter asserts no unit; `is_complete` ≠ sale.completed). `resalepoll.Sweep` is telegram-market-only by construction, so TON diffs go through `TONSweep`/`listingdiff` (proven by test). No unofficial venue tokens/APIs, no HTML scraping. |

`IndexedSaleToListing` maps one already-fetched active indexed sale to
a listing (fails closed unless `is_complete` is explicitly false with a
positive price and currency GRAM); it does not enumerate sales.

## Fail-closed semantics (all tested)

- Partial/early-terminated sweeps never emit `listing.removed`
  (telegram via `resalepoll`, TON via identical `TONSweep` logic).
- Unknown denominator → `denominator_unavailable` in the report;
  recorded-catalog evidence: all 151 collections from
  `tests/recorded/telegram/2026-12-03-public-sample.json` load with
  `Issued=nil` (sanitizer emits no collectible issued count) and plan
  to 0 gaps / 0 work / 151 skipped — never fabricated from
  `availability_remains`/`total`, slug prefixes never guessed.
- Unknown replay collection errors (`ErrNoFixtureData`) instead of a
  complete-empty page that would fabricate removals.
- Per-call context timeouts; pages **and** total items bounded per
  sweep (`MaxPagesPerSweep`, `MaxItemsPerSweep`, page ≤ requested limit).
- Source error → task failed, exactly one attempt (no retry storm),
  limiter parked with backoff; a provider flood wait parks in full.
- Fixture/snapshot JSON is closed-field and size-bounded; private
  fields (e.g. `sender`) are rejected at decode.

## Test evidence (2026-12-12, Windows workstation)

- `go vet ./services/scheduler/...` — clean.
- `go test ./services/scheduler/... -count=1 -v` — **PASS** (13 tests
  in `scheduler_test.go` + 3 cmd tests): limiter spacing/backoff/flood
  park; plan→replay→diff→normalize→sink (mint priority, created/
  changed/removed, payload validity, unsequenced events); partial
  no-removals; source-error single-attempt + park; max-items protocol
  bound; per-call timeout; unknown-collection + private-field fixture
  rejection; recorded-catalog 151×`denominator_unavailable`; `Run`
  cancel-after-2-passes; TON fixture sweep + `resalepoll` rejection;
  live-TON fail-closed; `IndexedSaleToListing` gates; fixture paging;
  cmd replay pass / `telegram-live` refusal / `live-ton` exit 3.
  No network in any test.
- `go test ./... -count=1` — all packages pass **except**
  `services/api-gateway` `TestItemsHandlersWithFakeSource` (USD price
  sort 400). That failure is in parallel lanes' uncommitted worktree
  modifications (`items_db.go`, `items_search*.go`, eventstore/projector
  files present at test time) and is independent of this lane:
  `go list -deps ./services/api-gateway/` contains no scheduler import.
  Re-verify that package after Lane integration; scheduler files were
  not touched to mask it.
- Live TON read: **NOT RUN.** `TestLiveTONCaptureSaleGated` is opt-in
  (`LOCHIN_SCHEDULER_LIVE_TON=1` + explicit contract/NFT binding env)
  and was skipped (env unset; reported by the test). It would prove
  only the existing single-binding path, which the 2026-12-11 recorded
  fixprice fixture already evidences; it cannot supply the missing
  paged endpoint. No credentials were loaded and no provider budget spent.
- Race detector: **NOT RUN** on this host (`-race requires cgo`).
  Per `AGENTS.md`, run `go test -race ./services/scheduler/...` on Linux.
- Binary smoke (`go run ./services/scheduler/cmd/scheduler -mode replay
  -fixture services/scheduler/testdata/telegram-listings.json
  -max-rps 1000 -page-size 2`, no snapshot): exit 0, report with
  `gaps=0, work=0, tasks=null` — an empty snapshot claims no work and
  fabricates no sweeps from fixture data alone, as designed.

## Documented follow-ups (not invented here)

1. DB-backed `SnapshotSource` (issued/known/active listings) once
   Lane 4's runner owns the schema — do not invent tables here.
2. Live MTProto resale source behind the same `resalepoll.Source`
   boundary, once deployed session custody exists (PR #22 prerequisite).
3. Live paged TON resale endpoint + collection mapping + price-unit
   approval (see adapter table) behind `TONSource`.
4. Replace `MemorySink` with the Lane 1 pipeline sink (sequence +
   durable append); scheduler emission order is already deterministic.
