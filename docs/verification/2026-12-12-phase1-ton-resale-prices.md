# Phase 1 round 4 lane 2 — TON resale prices (2026-12-12)

Scope: build the TON resale price path to the extent official TonAPI
documentation honestly supports it. No live TonAPI data calls were
made (documentation fetch only); all tests use httptest/fake clients.
Nothing is committed by this lane.

## Documentation evidence (official)

Fetched 2026-12-12 (documentation only, no API data calls, no
credentials used):

- `https://tonapi.io/v2/openapi.json` — official TonAPI v2 OpenAPI
  document served from the production origin. Extracted schemas:
  - Path `GET /v2/nfts/{account_id}` (`getNftItemByAddress`, "Get NFT
    item by its address") returns `NftItem`.
  - `NftItem.sale` → `Sale`; `sale` is **not** in `NftItem.required`
    (`address, index, verified, metadata, approved_by, trust`), so
    absent/null means no active sale.
  - `Sale`: required `address`, `market`, `price`; optional `owner`.
    `market` is an `AccountAddress`; `price` is a `Price`.
  - `AccountAddress`: required `address`, `is_scam`, `is_wallet`;
    optional `name` ("Display name. Data collected from different
    sources like moderation lists, dns, collections names and over.",
    example `"Ton foundation"`), `icon`.
  - `Price`: required `currency_type`, `value`, `decimals`,
    `token_name`, `verification`, `image`; optional `jetton`.
    `value` is a string with `x-js-format: bigint` (example
    `"123000000000"`); `decimals` integer (example `9`);
    `token_name` string (example `"Gram"`).
  - `CurrencyType` enum: `native | extra_currency | jetton | fiat`.
  - Path `GET /v2/nfts/collections/{account_id}/items` also returns
    `NftItems` whose items carry the same optional `sale` (not used
    here: the existing collection decoder deliberately omits sale,
    and per-item fetch keeps the existing enumeration contract).
- `https://tonapi.io/api-v2` (official API explorer index) confirms
  the same operations (`getNftItemByAddress`,
  `getItemsFromCollection`, `getNftItemsByAddresses`).
- `https://docs.tonapi.io/tonapi/rest-api/nft` (official NFT docs
  page) describes the NFT service operations.

No `sale_type`/auction distinction exists in the documented `Sale`
shape, and no slug/num/timestamp exists in `Sale` or `Price`. Those
absences are recorded limitations below, not filled by invention.

Recorded-fixture re-verification (this lane, grep over
`tests/recorded/` for sale/price/marketplace): still no TonAPI
sale/price evidence in recorded TonAPI fixtures
(`ton-nft-comparison`, `tonapi-onchain-share`, `tonapi-nft-getter`);
the only `price`-like hits are Telegram value-info fields and the
toncenter fixprice getter (`full_price_native` "0", a completed sale
on a different provider/shape). The pre-existing guard test
`TestRecordedTonAPIFixturesCarryNoPriceEvidence` still passes: it
guards recorded fixtures, which remain price-free; the price
evidence added here is the official OpenAPI document, not a fixture.

## Exact sale shape relied upon

`GET /v2/nfts/{account_id}` → `NftItem`:

- root `address` (string; raw or friendly form, normalized and bound
  to the requested canonical address),
- root `sale` (absent/null ⇒ no active sale), or `Sale` with:
  - `market.name` (optional string; the only marketplace signal
    selected — `market.address` is never decoded),
  - `price.currency_type` (enum above),
  - `price.value` (string integer in provider token minor units),
  - `price.decimals` (integer),
  - `price.token_name` (string, required).

Everything else (`owner`, `sale.owner`, `sale.address`,
`market.address`, `metadata`, `previews`, `collection`, `dns`,
hashes, `price.verification/image/jetton`) is ignored by omission
via select-before-decode. A JSON-number price value, missing/empty
`token_name`, non-integer or negative decimals, unknown
`currency_type`, missing `market`/`price`, or an address mismatch
fails closed.

## Implementation

### libs/tonapi (`nft_sale.go`, `nft_sale_client.go`)

- `NFTSale{Address, Sale *NFTSaleInfo}`, `NFTSaleInfo{MarketName
  *string, CurrencyType, TokenName, Value string, Decimals int}` with
  strict `Validate()` and closed-JSON `UnmarshalJSON`.
- `DecodeNFTSaleForAddress(data, address)`: select-before-decode as
  above; value stays an exact integer string (≤78 digits here; the
  38-minor-digit bound is enforced by the scheduler conversion).
- `CaptureNFTSale(ctx, address)`: one bounded single-attempt GET
  reusing the existing transport discipline (no redirects, 1 MiB cap
  via `sources.MaxObservationBytes`, `Authorization: Bearer` from the
  externally-loaded key, typed `RequestError`s:
  `TRANSPORT_UNAVAILABLE`, `RATE_LIMITED` (429), `HTTP_UNAVAILABLE`,
  `NFT_SALE_DECODE_UNAVAILABLE`). Endpoint constant
  `NFTItemEndpoint = "/v2/nfts/{account_id}"`.

### services/scheduler (`ton_sale.go`, `ton_live.go`, `ton_resale.go`, `scheduler.go`)

- `TONSaleFetcher` interface (`*tonapi.Client` satisfies it);
  `LiveTONSource` gains `SaleFetcher`, `SaleLimiter`, `SaleTimeout`.
  When `SaleFetcher != nil`, `TONEnumerationPage` enriches each page
  item (one bounded fetch per item, limiter-spaced, per-call timeout)
  and sets `SaleChecked`, `PricedObserved` and `SaleSkipped*` counts
  on the page; `TONEnumerate` aggregates them into
  `TONEnumerationResult`. A sale fetch error or address mismatch
  fails the page closed (`ErrSourceProtocol` on mismatch).
- Conversion (`TONSaleObservationFromTonAPI`), fail-closed and
  counted, never guessed:
  - Marketplace: `sale.market.name`, trimmed, case-insensitive exact
    match against the scheduler TON registry names `getgems` /
    `fragment` only. Missing/unknown/other (incl. `mrkt`) ⇒ skip.
  - Currency: `currency_type` must be `native`; `token_name` through
    `libs/money.ParseCurrency` (`TON`→`GRAM`, `Gram`→`GRAM`); only
    `GRAM`/`STARS` survive (the `sources.Listing` currencies).
    Anything else ⇒ skip.
  - Price: exact integer string rescale from provider `value` +
    `decimals` to the currency's `libs/money` minor units (GRAM
    scale 9, STARS scale 0): `decimals < scale` appends zeros;
    `decimals > scale` requires `decimals-scale` trailing zeros and
    strips them; a non-zero dropped digit, a zero price, or a result
    beyond 38 minor digits ⇒ skip. No floats anywhere.
- `TONSaleToListing(obs, giftID, slug, num, observedAt)` maps a
  priced observation to `sources.Listing` (source `ton`, provider
  `tonapi`, listed/changed at observation — the documented shape has
  no timestamps) **only** with caller-supplied observed slug/num.
- Sweep reporting: enumeration tasks report honest
  `price_available` (false unless every page was sale-checked),
  `priced_observed` and `sale_skipped_marketplace/token/price`;
  report totals aggregate them. The sweep injects its shared limiter
  + call timeout into a `LiveTONSource` copy so sale fetches share
  the page-fetch pacing budget. Enumeration still emits **zero**
  listing events: priced observations are not listings.
- `TONPage` still fails closed with `ErrResalePriceUnavailable`
  (with or without a sale fetcher): neither shape carries a
  slug/num, and the provider int64 index is not a num. This is the
  one deliberate deviation from a literal "only when not configured"
  reading — see limitations. The sentinel string is unchanged.
- cmd (`services/scheduler/cmd/scheduler`): in `live-ton` mode the
  credentials-configured client becomes the sale fetcher only with
  `-ton-prices-required`, which now routes to enriched enumeration
  (`ton_live.prices_available: true` in the summary). Without
  credentials the legacy missing-endpoint exit-3 path is unchanged
  (no network). The previous cmd expectation (configured +
  prices-required ⇒ static exit 3) is updated to the
  unconfigured case because the configured path now performs real
  per-item fetches and cannot be exercised offline through `run()`
  (production client); library tests cover the configured behavior.

## Tests (all offline)

- `libs/tonapi/nft_sale_test.go`: synthetic-from-docs shapes over
  httptest loopback (capture + exact path/auth assertions) and
  transport-fake single-attempt/error-kind/cancel/oversize cases;
  negatives (float and JSON-number price rejected, missing/empty
  token, float/string/negative decimals, leading-zero/negative
  value, missing market/price, unknown currency type, wrong item
  address, case-duplicate keys); owner/market/sale-address/metadata
  poison fields (deliberately invalid addresses) prove non-decode —
  marshaled output contains no owner/private strings; closed-JSON
  round-trip; seed fuzz target.
- `services/scheduler/ton_sale_test.go`: conversion table (market
  unknown/missing/other, token unknown/USD/jetton, exact rescale
  up/down, inexact drop, zero, 38-digit overflow incl. via padding);
  enrichment over the loopback enumeration fake with priced vs
  unpriced mix and per-kind skip counts; limiter spacing asserted on
  a fake clock (500 ms gaps at 2 rps, one fetch per item); fetch
  error and address mismatch fail closed; `TONSaleToListing`
  slug/num binding; end-to-end `SweepOnce` enriched enumeration
  (price_available true, priced/skipped counts, zero events, empty
  sink); `TONPage` slug-gap lock.

Verification run by this lane:

- `go vet ./libs/tonapi/... ./services/scheduler/...` — clean.
- `go test ./libs/tonapi/... ./services/scheduler/... -count=1` — ok.
- `go vet ./...` — clean. `go test ./... -count=1` — all packages ok
  (concurrent lanes' uncommitted files were present in-tree; suites
  here are disjoint). `gofmt -l` on touched trees — clean.

## Remaining approvals / limitations (not claimed)

1. **Live verification pending**: no live TonAPI sale payload has
   been observed. Real `sale.market.name` display values (exact
   casing/spelling for Getgems/Fragment accounts), `token_name`
   spellings (`Gram` vs `TON`), `decimals` for native Gram (expected
   9), and whether `sale` presence always means an active
   fixed-price listing (no auction/type distinction in the schema)
   must be confirmed on the authorized test server with a real
   listed gift NFT before enabling beyond tests. Market mapping is
   deliberately name-only: `market.address` is never decoded, so a
   live name variant (e.g. `"Getgems.io"`) will skip+count rather
   than guess — acceptable, but may need an operator-approved
   exact-name addition after live evidence.
2. **Slug/num gap**: slug-bearing `sources.Listing` production from
   TON enumeration+sale remains blocked (§6.3.4 metadata-name
   parsing is unverified ⚠️ and metadata is content this slice
   does not decode). Until an observed address→slug binding exists
   (e.g. from Telegram item detail), `TONPage` stays
   `ErrResalePriceUnavailable` and enumeration emits no listing
   events even when prices are checked. `TONSaleToListing` is ready
   for a caller that knows slug/num.
3. **Cost**: enrichment is one extra request per enumerated item,
   limiter-paced; at 1 rps this bounds enumeration+pricing
   throughput. Bulk endpoints (`/v2/nfts/_bulk`, collection items
   with embedded `sale`) are documented but not used — a follow-up
   could revisit if live evidence shows embedded sale is populated.
4. No DB, migration, public route, or OpenAPI change; no live
   network, credentials, or personal data touched.
