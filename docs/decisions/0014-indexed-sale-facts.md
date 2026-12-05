# ADR 0014: Keep indexed fixed-price contract facts separate from sale events

Date: 2026-12-04. Status: accepted for the Phase 0 source-contract slice only.
Plan: §6.3, §7.3, §7.7, §16, §18 and §20.2/§20.4. The original plan is unchanged.

The [official TON v3 documentation](https://docs.ton.org/api/v3/nfts/get-nft-sales-and-auctions)
describes a contract-address lookup at `GET /api/v3/nft/sales`. Its response
example exposes `nft_sales`, asset bindings, hashes, source times and selected
contract details. The published example also contains owners and metadata;
retaining the complete response would cross the privacy boundary.

[Nodit's compatible endpoint documentation](https://developer.nodit.io/en/chains/ton/api-v3/nftsales/),
updated 2026-11-27 and read on 2026-12-04, names the three provider kinds and
explains that a completed fixed-price contract may have sold or been cancelled.
It describes a price scale, but it is a different provider. This slice does not
promote that scale into a verified Toncenter currency/ABI fact. Official
Toncenter machine-readable schema paths and repository retrieval attempts were
unavailable during this investigation; no upstream schema pin or live
compatibility claim is invented from the documentation example.

## Decision

Accept one explicit `getgems_sale` contract/NFT binding per opt-in capture. Both
addresses must be independently supplied in canonical raw form, must differ,
and must match the selected response row. Empty results remain unavailable;
more than one row, a mismatched binding or an unsupported kind fails closed.
Getgems auctions, telemint and Telegram P2P contracts need separate decoders.

Project only asset addresses, provider kind, optional code/data hashes, raw
creation time, exact last-transaction logical time, nullable completion and
the source price. `full_price` is a canonical decimal integer string of at
most 38 digits, with no floating-point conversion. Currency, unit/scale, fees
and FX conversion are unavailable. Source zero, false and null remain distinct.
Raw creation time zero is preserved and never displayed as a fresh observation.

Expose `not_complete`, `complete_outcome_unavailable`, or `unavailable`.
None establishes an active listing or a sold/cancelled outcome. Last-transaction
logical time alone provides neither transaction/message identity nor finality.
Code hashes are observations, not an approved ABI allow-list. No event is
published, and no database, ownership, price index or public route is updated.

Discard seller/owner/bidder identities, fee recipients, nested NFT contents,
address books, media and arbitrary metadata before serialization. Raw bodies
and raw errors are never logged or saved. Unknown optional source fields may
be dropped; consumed case aliases, duplicate keys, malformed/oversized/deep JSON
fail closed. Normalized bundles use closed object contracts at every level.

The existing verified TLS 1.3 client makes one bounded request to the fixed
Toncenter origin with its external key. No discovery, redirect, retry, polling
or unlisted venue token is added. A snapshot digest detects retained-fact
changes; it is not signed provenance or a blockchain proof. Replay validates
the digest, binding, exact bounds, timestamps and recomputed completion facts
without reading credentials or constructing a source client.

## Verification and remaining gates

Four explicitly synthetic bundles cover not-complete, complete, unknown and
empty results. Unit/contract tests cover private-field omission, precision,
binding/semantic tampering, bounded failures, offline replay and strict JSON.
The CLI provides safe summaries and per-call timing in the retained bundle;
daemon metrics/alerts and a production dashboard remain part of the eventual
ingestion feature, not established by this offline slice. See
[verification](../verification/2026-12-04-toncenter-sales.md) and
[the runbook](../../ops/runbooks/toncenter-sales.md).

Representative sanitized live fixtures, pinned provider schema, approved code
hashes and ABIs, currency units, lifecycle/finality evidence, provider budgets
and comparison, auctions/telemint/P2P and the remaining Spike B gates are open.
