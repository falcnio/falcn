# ADR 0040: Getgems auction getter decoding (V3R3 + V4R1), live-verified

Status: accepted for Spike B (engineering slice; deployment proof and
V4R1 live compatibility remain open — no known V4R1 auction address
exists in the catalog).
Date: 2026-12-11. Plan: §6.3, §7.3/§7.7, §16, §18, §20.2 Spike B.

The Getgems pin (`api/upstream/ton-getgems/`) now also pins the exact
bytes of `getgems_nft_auction_v3r3.types.tolk` and
`getgems_nft_auction_v4r1.types.tolk` at catalog revision
`7dc57067d85c95dc25c09ccaaf108eaba62f6303` (5 files; pin digest
recomputed; `ops/verify_getgems_catalog.py` now also asserts both
auction reply layouts field-by-field). The official catalog HEAD is
that same revision, and it contains no Telegram P2P sale/offer
contracts (checked 2026-12-11: `data/` has getgems/fragment/telemint
including `telegram_gift_nft_item`, but no telegram/p2p/offers
directory; Getgems offer contracts are marketplace contracts, not
Telegram P2P). The P2P route therefore remains: authoritative source
required from Telegram or observed deployments with proof — recorded,
not invented.

`libs/toncenter` decodes `get_auction_data` (V3R3, 22 slots) and
`get_auction_data_v4` (V4R1, 26 slots) from the pinned reply layouts,
retaining only numeric/bool slots (activation/end flags, end time,
last/min/max bid as exact strings, step time, fee factors/bases,
timestamps, query id, plus V4R1 broken-state/public-key). Address
slots (marketplace, NFT, seller/owner, last bidder, fee recipients,
Jetton wallets) are never decoded. Outcomes are flag-derived only:
`not_activated`, `active`, `cancelled`, `ended_with_bid`,
`ended_no_bid`. A block-bound capture mirrors the fixprice capture:
two code reads, then at most one getter read at the same
masterchain height when the pinned hash matches.

Live evidence: one bounded capture on the catalog-known V3R3 auction
address completed with code/getter block agreement, getter status
`observed`, outcome `cancelled` (activated, ended, canceled, last bid
0); the bundle (`tests/recorded/ton-getgems-auction/`) replays
offline and schema-validates
(`api/schemas/ton-getgems-auction-capture.schema.json`),
`deployment_verified=false` unchanged. V4R1 has no catalog known
address; its decoder is synthetic-only until a deployed instance is
observed. Remaining Spike B items are tracked in the phase-0
assessment (storage-cell decoding, on-chain share, sustained budgets,
deployment proof), not papered over here.
