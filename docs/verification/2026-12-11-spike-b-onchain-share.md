# Spike B on-chain share — bounded probe (2026-12-11)

Question (plan §20.2 Spike B): what share of issued gifts exists on-chain?

Denominator (exists in recorded wire data): the sanitized recorded Telegram
value sample (`tests/recorded/telegram/2026-12-03-value-sample.json`) carries
`availability_issued=450477`, `availability_total=482271` on ChillFlame gift
wire objects. Note the normalized `sources.Gift` DTO currently drops
availability fields — denominator data exists upstream but is not yet in the
canonical DTO (recorded as a DTO extension candidate).

Numerator (not obtainable from a bounded read): for the ChillFlame TON
collection (`0:65049e27…08b8`, from recorded discovery):

- TonAPI `GET /v2/nfts/collections/{address}` (1 request, HTTP 200) returns
  metadata/next_item_index=-1 sentinel but **no size/count field**.
- Toncenter v3 `GET /nft/items?collection_address=…&limit=1` (1 request,
  HTTP 200) returns items with full fields but **no total count**.

Counting would require paging the entire collection at provider page/limit
ceilings (potentially hundreds of thousands of items → hundreds-to-thousands
of requests), which exceeds a bounded Spike B probe and provider etiquette.
This is exactly the Phase 2 TON bulk backfill workload, not a Phase 0 read.

Conclusion: on-chain share is **not measured**. Denominator method is proven
(Telegram wire availability), numerator method is defined (bulk TON items
enumeration by collection, deduplicated by NFT address), and the measurement
belongs to the backfill milestone where paged enumeration is already
required. No share figure is claimed anywhere in this repo.
