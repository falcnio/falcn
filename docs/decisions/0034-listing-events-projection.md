# ADR 0034: Listing DTO, events and projection with floors

Status: accepted for the Phase 1 foundation.
Date: 2026-12-11. Plan: §6.2/6.3 listings, §7.5 listings table, §7.7, §11.

Add a typed `sources.Listing` observation (slug/gift/num, market, currency,
exact minor-unit price string, listed/price-changed times; sources
telegram/ton) and the three §7.7 payloads `listing.created`,
`listing.price_changed`, `listing.removed`. Normalizer keys are
deterministic from slug+market+timestamps+price, so re-observation dedupes;
price-changed may carry a null previous price (never guessed); removed
carries reason (sold/cancelled/expired/delisted) and optional last price.

The projector applies them to the existing `listings` table: created inserts
an active row only when the item exists (partial active-unique index makes
replays safe), price-changed updates price/currency/times under
`last_seq` guard, removed sets status sold=2/cancelled=3 (delisted maps to
cancelled)/expired=4. `price_usd_micro` stays null — no FX is invented.
Listings for unknown items are skipped, not fabricated.

API: `ItemDetail.listings` lists active listings (exact money via
`money.FromMinor`, decimal on the wire); `CollectionDetail` gains
`listed_count` and per-currency `floors` (cheapest active per currency, no
cross-currency `best_listing` until FX exists). Items list accepts
`listed=true|false` and `market=` in-list filters against the projection.
No source adapter produces `sources.Listing` yet (resale price extraction
is follow-up); no migration change was needed.
