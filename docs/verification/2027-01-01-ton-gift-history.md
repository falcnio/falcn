# TON history of on-chain gifts: TonAPI and Toncenter v3 (2027-01-01)

Measured before building (plan §6.3.1, ADR 0046). Read-only calls from a
workstation, **without API keys**, on six gifts of one collection, Chill Flame
(`0:65049e27d35a6661ecf954f77c5a8e7df2cf1a81b402c953a3b9c5cac4b0c08b`). Raw
responses are not kept in the repository: they hold third-party wallets and
transfer payloads.

## The six gifts

| Gift | State | TonAPI events | Toncenter transfers | Deployment found |
|---|---|---|---|---|
| #197805 | listed, Marketapp | 2 | 2 | yes |
| #52525 | listed, Getgems | 2 | 2 | yes |
| #350858 | Getgems, moved often | 4 | 5 | yes |
| #337 | held by an address | 3 | 2 | yes |
| #143130 | never moved | 1 (mint) | 0 | yes |
| #65100 | held by "Fragment Gift Minter" | 2 | 1 | yes |

TonAPI counts the mint and groups by trace; Toncenter counts single transfers.
The two agree on who received the gift and when.

## TonAPI

- `GET /v2/nfts/{nft}/history` works but TonAPI's own OpenAPI marks it
  **deprecated**. The named replacement, `GET /v2/accounts/{nft}/nfts/history`,
  returned an empty list for all six NFT addresses.
- One entry is a whole trace. Its `event_id` equals Toncenter's `trace_id`, not
  the item's transaction hash, and its `lt` is the trace's.
- An entry lists **every NFT transfer in the trace**. The listing of #197805 had
  38 transfer actions over 19 NFTs; 2 were this gift's. The existing
  `ton-gifts-indexer -mode history` does not check the action's `nft` field, so
  it would record other gifts' transfers as this one's. That mode is not what the
  timer runs (sales). Whether it was ever run by hand on production was not
  checked.
- The mint appears as a transfer from the collection.
- Anonymous limits: pages above 100 rows are refused (401); ten calls back to
  back passed, then 429; 13 of 25 passed in 8.7 s. Published free limit: 1
  request a second. A keyed limit was not measured.

## Toncenter v3

- `GET /api/v3/nft/transfers?item_address=` returns one row per transfer with the
  item's transaction hash and `lt`, the old and new owner and the `trace_id`. Its
  address book gives each account's interfaces (`wallet_v5r1`,
  `nft_sale_getgems_v4`) and domain.
- It takes many items at once (1,000 documented). Measured: 50 gifts, 147 rows,
  0.23 MB, 0.9 s; 200 gifts, 583 rows, 0.94 MB, 1.7 s. A full page of 1,000 rows
  is 1.8 MB, above our 1 MiB response cap.
- Rows can carry `forward_payload`, which may hold a text comment. It must be
  dropped.
- **The mint is not a transfer.** The item's first transaction
  (`/api/v3/transactions?account=&sort=asc&limit=1`) is its deployment by the
  collection on all six.
- `/api/v3/nft/items` gives `on_sale`, `sale_contract_address` and `real_owner`.
  The seller matched TonAPI's on both listed gifts.
- A listing is two rows in the same second: owner → marketplace router → sale
  contract (Getgems and Marketapp). Marketapp's contract reports
  `nft_sale_getgems_v4`, so the interface does not name the marketplace.
- Collection-wide queries need a time window: oldest-first transfers, and
  messages by collection, both timed out (500) without one.
- Median latency 0.41 s for transfers (max 1.2 s), 0.42 s for the first
  transaction.
- Anonymous limit: two calls back to back passed, then 429; at 1.0 s spacing 1 of
  8 was refused. No `Retry-After`. Published: 1 request a second without a key,
  10 with a free key, 25 on Plus. A keyed limit was not measured.

## Against Fragment's gift pages

Three gift pages (#197805, #350858, #337) read once by hand, taking only the time
and wallet columns. Every Fragment row equals a Toncenter transfer: same second,
same receiving wallet. "Minted" equals the deployment time. #350858 has six
changes on chain; Fragment shows five and drops the mint.

## How much gifts move

- The first 200 gifts in TonAPI's collection listing (not a random sample): 29
  never moved; the other 171 have a median of 2 transfer rows and at most 18.
  31 of the 200 have more than five, so Fragment would cut them off. Rows include
  router hops.
- The whole collection: 4,503 rows over 1,892 gifts on 2026-12-15, and 2,972 over
  1,480 on 2026-12-27. One collection only; not extrapolated to the others.

## Not measured

Keyed limits, calls from the server, a second collection, a gift listed on
Fragment itself, an auction, a burned gift and event storage size.

## Sources for published limits

- <https://docs.ton.org/llms/api/rate-limit/content.md>
- <https://docs.tonconsole.com/tonapi/dapp/free-limits>
- <https://tonapi.io/v2/openapi.json>
- <https://toncenter.com/api/v3/doc.json>
