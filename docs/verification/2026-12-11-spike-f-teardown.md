# Spike F competitive teardown — Gift Asset (actual spec, 2026-12-11)

Source of truth inspected directly (not marketing): OpenAPI spec at
`https://giftasset.gifts/openapi.json` (100,163 bytes, SHA-256
`5d71a9f3e1926f20c493ea0ad8d7ea34163c9c1e078c4cb70f03673959521d48`,
title "GiftAsset API" v1.0, server `https://giftasset.gifts`) and the repo
`DOCS.md` (25,455 bytes, SHA-256
`1e1e1e405664fdd501653ec4e41256463e9bb0e7ea48fbbeef79aeeda15f4266`).
Auth: `ApiKeyAuth` header `X-API-Key`. Responses use ad-hoc
`{code, message}` problems (401/400/422/500); there are **zero component
schemas** — shapes are inline per operation, several array responses are
undocumented in the spec itself (examples exist only in DOCS.md).

## Surface (41 operations, gifts only)

- **Item/user:** `get_gift_by_name` (attributes with permille + readable
  rarity, `market_floor` avg/min/max, per-provider floors, Fragment
  lottie/jpg media, `last_updated_at`), `get_gift_by_user` (v1/v2),
  `get_all_collections_by_user` (by Telegram username, offset paging),
  `get_user_profile_price`.
- **Prices/floors:** `POST /gifts/floors/resolve` (batch scopes, ≤500
  triples, ≤20 with number; native listing floors + model-sale fallback),
  `get_gifts_price_list` (+history), `get_unique_gifts_price_list`,
  `get_gifts_backdrops_floor`, per-provider sales histories/volumes
  (limit/offset), last sales, top/unique deals, collection offers.
- **Analytics:** marketcap, greed/health indexes, emission distributions,
  craft/burn stats, valuation snapshot, lifecycle, volume time series.
- **Media files:** `GET /data/original/{collection_name}` and
  `GET /data/{collection_shortname}/{attribute_type}/{attribute_name}`
  (component PNGs). Item media hotlinks Fragment composed renders.

## Gaps vs Lochin's planned API (§9/§11)

| Lochin plan | Gift Asset spec evidence |
|---|---|
| Filter DSL any-combination search + disjunctive facets | No generic search endpoint; per-endpoint params only |
| Usernames + +888 numbers | Gifts only |
| Coverage/completeness endpoint | None |
| Memory, `as_of` time travel, daily snapshots/bulk | None (history endpoints are sales series, not state replay) |
| Changefeed/webhooks/streaming (§12 partner plane) | None in spec (no websocket tokens; limit/offset polling) |
| Keyset cursors, exact money strings, per-field freshness/provenance | Offset paging; float prices in examples; only per-gift `last_updated_at` |
| Two-way partner ingest | None |

## Strengths to respect / adopt

Batch floor resolution, price-list history with premarket variants,
per-provider sales/volume reconciliation, deals endpoints, user-profile
valuation, and component media files. Lochin's Phase 1 should prioritize
floors (shipped v0), price history, and deals-adjacent reads; analytics
indexes (greed/health) are product work, not differentiators.

Lochin's structural edges remain unimplemented by the competitor in its
public spec: provable coverage, Memory/as_of, generic faceted search,
multi-asset scope, exact money, and the partner plane. Freshness there is
a single `last_updated_at`, not per-field provenance.
