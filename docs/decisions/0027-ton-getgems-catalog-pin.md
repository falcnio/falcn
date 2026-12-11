# ADR 0027: Pin Getgems sale/auction code hashes from the official TON catalog

Status: accepted for bounded Phase 0 Spike B evidence.
Date: 2026-12-11. Plan: §6.3, §6.4, §16, §18, §20.2/§20.4.

The indexed Getgems fixed-price and auction projections (ADR 0014/0015) had
synthetic replay only: no approved code hashes, no ABI reference. The
official TON catalog (`ton-blockchain/abis`) at the already-pinned revision
`7dc57067d85c95dc25c09ccaaf108eaba62f6303` does carry `data/getgems/` with
`GetgemsNftFixpriceSale*` (V1, legacy, V2, V3, V3R2, V3R3, V4R1) and
`GetgemsNftAuction*` (V1, V2, V3R2, V3R3, V4R1) contracts, each with a code
hash and types path in `info.toml`. The same revision has no Telegram P2P
sale/offer contract directory, so P2P decoding still has no official anchor.

Pin exact upstream bytes of `data/getgems/info.toml` and the repository
`LICENSE` under `api/upstream/ton-getgems/` plus a `pin.json` listing the
twelve contracts (seven fixprice-sale, five auction) with family, code hashes
and types paths. `ops/verify_getgems_catalog.py` cross-checks every pinned
hash and types path against the pinned TOML offline; the Go loader in
`libs/toncenter/getgems_catalog.go` verifies the compiled pin digest and file
digests and exposes hash → family/contract lookup only. Unknown hashes fail
closed; no family is guessed from provider type, name or opcode.
`deployment_verified` stays false: a catalog match says nothing about code
deployed at an account/height.

One bounded live attempt followed the existing block-bound code-capture
tool on the catalog known addresses for FixpriceSaleV3R3 and AuctionV3R3
(two reads each, plus one connection probe that returned HTTP 200). All
captures returned the generic unavailable summary and retained no bundle;
the root cause (capture/decode path) was not diagnosed further and no retry
loop was started. Live code compatibility for Getgems sale/auction accounts
therefore remains unproven, exactly as deployment proof does.

Deferred: storage/message layout decoding from the pinned types files,
integration of Getgems references into account-code bundle facts (needs a
schema decision), Telegram P2P contracts (no official catalog entry at this
revision), Fragment collection/item pins under `data/fragment/`, currency
unit/fee verification, and all sustained provider budgets. No public route,
migration or live ingestion changes.
