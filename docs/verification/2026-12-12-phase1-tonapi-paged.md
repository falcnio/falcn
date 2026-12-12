# Phase 1 Lane 2 — TonAPI paged collection enumeration — 2026-12-12

Scope: `libs/tonapi/**` only, on `phase1-continuation`, uncommitted.
No scheduler/projector/gateway/shared-doc edits. Plan refs: §6.3.1
(TonAPI collection items), §6.3.4 (paged backfill per collection),
§6.4 (no unofficial venue tokens/APIs), §16 (privacy by design).

## Endpoint evidence basis (in-repo only)

| Claim | In-repo evidence |
|---|---|
| Paged endpoint `GET /v2/nfts/collections/{collection}/items?offset=&limit=` | `ops/measure_onchain_share.py:115` (live capture path construction); recorded bundle below |
| Envelope key `nft_items`; provider `total` usually absent/null, exhaustion inferred from short page | `ops/measure_onchain_share.py:45-62` (`decode_page`), `capture` termination `count < page_size` at lines 130-132 |
| Recorded live run: ChillFlame collection `0:65049e27…`, page_size 1000, 59 pages, offsets 0…58000, final short page count 188, exhausted, 58188 items | `tests/recorded/tonapi-onchain-share/2026-12-11-chillflame.json` (replayed by `TestCollectionItemsRecordedShareBundleTerminationEvidence`) |
| Per-item selected fields: `address`, nested `collection.address`, signed int64 `index` (TonAPI indexed domain); friendly/raw addresses both accepted by the in-repo consumer and stored raw | `ops/compare_ton_nft.py:67-77` (`tonapi_nft` branch), `canonical_address`/`raw_address` at `services/tg-ingest/lochin_tg_ingest/adapter.py:63-84`; recorded item `tests/recorded/ton-nft-comparison/2026-12-05-ChillFlame-337.json` (TonAPI `source_index "-3824455680331982542"`, `index_domain "int64"`) |
| Plan authorizes TonAPI collection-items paging for backfill | `lochin-project-plan.md:474` (§6.3.1), `:496` (§6.3.4) |
| Toncenter exposes only single-binding reads; paged resale query missing | `services/scheduler/ton_resale.go:15-39` (`ErrLiveEndpointMissing` pieces 1–3) |

Assumption made explicit: collection-items elements are the same NFT
object shape as the single-item decoder selects (address/collection/
index). No recorded raw collection-items page exists in the repo (the
share probe retained counts only, by design). If the live element shape
differs, decoding fails closed rather than guessing. The opt-in live
smoke exists to measure exactly this and **was not run** (no external
credential file wired in this environment; see below).

## API added (exact)

```go
const CollectionItemsEndpoint = "/v2/nfts/collections/{account_id}/items"
const MaxCollectionItemsLimit = 100

type CollectionItem struct {
    Address           string  `json:"address"`
    Index             *string `json:"index"`              // signed int64 decimal; nil = unavailable, never 0
    CollectionAddress *string `json:"collection_address"` // nil = unavailable
}

type CollectionPage struct {
    CollectionAddress string           `json:"collection_address"`
    Offset            int              `json:"offset"`
    Limit             int              `json:"limit"`
    Items             []CollectionItem `json:"items"`
    Total             *int64           `json:"total"`       // provider-reported when present; never used for termination
    HasMore           bool             `json:"has_more"`    // exactly len(Items) == Limit
    NextOffset        *int             `json:"next_offset"` // nil unless HasMore
}

func DecodeCollectionItemsPage(data []byte, collectionAddress string, offset, limit int) (CollectionPage, error)
func (c *Client) CaptureCollectionItemsPage(ctx context.Context, collectionAddress string, offset, limit int) (CollectionPage, Call, error)
```

Discipline mirrors `CaptureNFTData`/`libs/toncenter`: one attempt, no
redirects (`ErrUseLastResponse`), 20s client timeout, TLS via
`sources.NewHTTPTransport()`, `Authorization: Bearer` only from the
existing external-file credential loader (`sources.ReadExternalProviderKey`
at the call site; never a flag/env-committed secret), 1 MiB body cap
(`sources.MaxObservationBytes`). Typed errors: `RATE_LIMITED` (429),
`HTTP_UNAVAILABLE` (other non-200 incl. 5xx/3xx),
`TRANSPORT_UNAVAILABLE` (transport/timeout), 
`COLLECTION_ITEMS_DECODE_UNAVAILABLE` (oversize/malformed); context
errors pass through. Pre-network validation: canonical raw collection,
`0 <= offset <= 100000000`, `1 <= limit <= 100` (the recorded probe
needed 16 MiB for 1000-item pages, so larger pages fail closed on
oversize instead of truncating).

Privacy posture: owner is **not decoded at all** — following the
`get_nft_data` slots 3–4 precedent, fields are selected before decode
(root: `nft_items`, `total`; item: `address`, `index`, `collection`,
`collection_address`) and owner/preview/metadata/sender/recipient/
message-shaped fields are ignored by omission. A present item
collection (nested or flat, raw or friendly wire form normalized to
raw with CRC16-XMODEM verification for friendly tags 0x11/0x51) must
agree with the requested collection and with itself, else the page is
rejected. Duplicate item addresses or indexes within a page are
rejected. Normalized types use the closed-JSON boundary
(`sources.DecodeObject` via the package `decodeClosed`) so persisted
forms reject unknown/duplicate/case-aliased keys.

## What remains unavailable: resale prices

No in-repo evidence supports a paged TonAPI resale-price endpoint, and
none was invented: this primitive carries **no price field**, and
membership is never presented as a listing. Still missing for live TON
resale enumeration (per `ErrLiveEndpointMissing`, unchanged):

1. An approved paged collection-scoped resale query (Toncenter today
   offers only single-contract reads: `CaptureSale` etc.). Endpoint,
   ownership filters and unit approval for `IndexedSale.FullPrice` as
   GRAM nano-units are required before any price is read; `is_complete`
   alone never means `sale.completed`.
2. The collection-address → `gift_id` mapping input.
3. A decision/approval for which source owns resale prices (approved
   Toncenter paged sales vs Telegram MTProto resale, which already has
   an adapter, vs §6.4 partner venue ingest). Unofficial venue token
   APIs and HTML crawls remain prohibited.

Until (1)–(3) exist, `listing.created`/`listing.price_changed` from TON
stay unavailable; this lane unblocks only membership enumeration
(address/index/collection) for completeness/backfill sweeps.

## Verification (this lane, uncommitted)

- `gofmt` clean; `go vet ./...` passes; `go test ./... -count=1` passes
  (all packages, incl. `libs/tonapi` at 89.3% statement coverage).
- New tests: synthetic wire replay (labeled synthetic in
  `libs/tonapi/collection_items_test.go`, derived from the Python
  decoder shapes above) covering selected-fact decoding, private-field
  omission, missing-index→null, friendly raw normalization (both tags),
  termination (empty/short/full + `NextOffset`), duplicate
  address/index, foreign/disagreeing collection, malformed index/total,
  over-limit delivery, closed-JSON tamper rejection, recorded-bundle
  offset/count derivation, single-attempt client error kinds
  (429/503/302/malformed/oversize/transport/cancel), and
  no-network invalid-parameter rejection. Seed corpus of
  `FuzzCollectionItemsPage` runs in the normal suite.
- Fuzz campaign: **not completed** — a 10s fuzz run failed at corpus
  truncation with "not enough space on the disk" (workstation C: ~166 MB
  free); environmental, not a decoder failure. Rerun when space allows.
- Live smoke: **not run**. `TestCollectionItemsLiveSmokeOptIn` is
  skipped unless `LOCHIN_TONAPI_LIVE=1` plus
  `LOCHIN_TONAPI_LIVE_COLLECTION` and external
  `LOCHIN_TONAPI_CREDENTIALS_FILE` are set; it would make one limit-5
  request and log only counts/timing. No UTC/block/latency claim is
  made. Concurrent lanes had unrelated dirty files during verification;
  this lane's files are listed below and its packages pass independently.

## Limitations

- Index is the provider int64 domain only; negative values are the
  provider bit-cast and are never converted to the uint256 getter
  domain (no common block, no chain proof). Membership is
  provider-indexed, not authoritative chain truth.
- 1000-item provider pages exceed the 1 MiB cap; callers must page at
  ≤100 items and treat oversize as unavailable, possibly partial.
- Exact-full final page reports `HasMore=true` and terminates only on
  the following empty page (conservative; matches the recorded probe).

## Files changed

- `libs/tonapi/collection_items.go` (new: types, validation, selection
  decoder, closed JSON)
- `libs/tonapi/collection_items_client.go` (new: bounded single-attempt
  client method)
- `libs/tonapi/collection_items_test.go` (new: synthetic replay,
  pagination, error-kind, recorded-derivation, fuzz seeds)
- `libs/tonapi/collection_items_live_test.go` (new: env-gated opt-in
  live smoke, skipped by default, not run)
- `docs/verification/2026-12-12-phase1-tonapi-paged.md` (this doc)

No existing files were modified; no new recorded fixtures were created
(existing recorded data was replayed read-only).
