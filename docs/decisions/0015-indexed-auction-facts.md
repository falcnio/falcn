# ADR 0015: Keep indexed auction flags separate from settlement events

Date: 2026-12-04. Status: accepted for the Phase 0 source-contract foundation.
Plan: §6.3, §6.5, §7.3/§7.7, §16, §18 and §20.2/§20.4. The original plan is unchanged.

The [official TON endpoint documentation](https://docs.ton.org/api/v3/nfts/get-nft-sales-and-auctions)
describes the contract-address lookup shared by sales and auctions.
[Nodit's compatible-provider documentation](https://developer.nodit.io/en/chains/ton/api-v3/nftsales/)
describes the auction details and identifies `getgems_auction` as a separate kind.
Both were reviewed on 2026-12-04. The official example displays fixed-price
details; the auction shape is a candidate based on the compatible provider,
not a successful live Toncenter compatibility measurement or upstream schema pin.
Getgems/TON ABI repository tree retrieval was unavailable during this run. No
approved ABI or code-hash catalogue is inferred from documentation/search results.

## Decision

Add a closed, separately versioned indexed-auction projection. Reuse the exact
contract/NFT binding validation from the fixed-price slice, including distinct
canonical raw addresses and a single matching row. Only `getgems_auction` is
accepted. Fixed-price, telemint, P2P and unknown families fail closed.

Retain optional source hashes, raw creation/LT facts, end/cancel flags,
deadline/last-bid timestamps and exact last/min/max bid integer strings. Missing
fields remain null; source zero and false remain observed values. Bids use the
existing 38-digit bound without floating-point conversion. Currency, scale,
fees, next-bid arithmetic and FX are unverified. Timestamp acceptance is
deliberately narrowed to nonnegative uint32 seconds; unsupported values fail
closed. Creation/last-bid timestamps after observation are rejected at replay.
Future deadlines are permitted and never used to compute lifecycle state.

Expose provider-end-flag summaries: `not_ended`, `ended_outcome_unavailable`,
or `unavailable`. Past deadlines, zero bids, cancel flags and even conflicting
provider flags do not establish an active listing, winner, bid count, settlement,
refund or canonical cancellation. Both raw flags remain independently visible
as provider facts. Empty results cannot remove listings/auctions. No event is
published and no database or public route is changed. LT alone supplies no
event identity/finality; observed hashes are not ABI approval or chain proof.

Exclude `last_member`, other bidder/owner/seller/beneficiary identities,
fee recipients, arbitrary NFT metadata, address books, bodies and media before
serialization. No bidder pseudonym or linkable identifier is retained. Strict
normalized contracts reject extra/case-aliased/missing fields and duplicate keys.
Source decoding drops unknown optional fields while rejecting malformed, deep,
oversized or ambiguous JSON and consumed aliases.

Capture is opt-in through paired auction flags and performs one GET to the
existing fixed Toncenter origin. Existing verified TLS 1.3, timeout/size,
redirect/retry and safe-error policies apply. Replay precedes credential
loading/client construction. The snapshot digest plus semantic validation
protects retained-fact integrity, not authenticated provenance.

## Verification and gates

Six synthetic fixtures cover not-ended, ended, raw-cancelled, observed-zero,
unknown and empty states. Go/Python tests cover identity omission, precision,
time/flag independence, bounded failures, cancellation, offline CLI replay and
recomputed-hash semantic tampering. See
[verification](../verification/2026-12-04-toncenter-auctions.md) and
[the runbook](../../ops/runbooks/toncenter-auctions.md).

Bundles record per-call elapsed/observation metadata; the CLI emits safe status.
Persistent ingestion metrics/alerts/dashboard, live fixtures, provider-schema
pinning, approved code hashes/ABIs, lifecycle/finality evidence and sustained
production budgets remain open, as do the other Spike B/Phase 0 exit gates.
