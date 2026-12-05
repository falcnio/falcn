# ADR 0016: Bind telemint asset facts without inferring ownership or settlement

Date: 2026-12-04. Status: accepted for the Phase 0 source-contract foundation.
Plan: §6.3/§6.6, §7.2–7.3/§7.7, §16, §18, §20.2/§20.4. Requirements are unchanged.

The [official TON indexed endpoint](https://docs.ton.org/api/v3/nfts/get-nft-sales-and-auctions)
describes the shared lookup request. [Nodit's compatible-provider reference](https://developer.nodit.io/en/chains/ton/api-v3/nftsales/)
describes telemint details and the NFT-as-contract binding. Its response shape
is a candidate for Toncenter compatibility, not a live measurement or a pinned
Toncenter schema. Both references were reviewed on 2026-12-04.

Also read the first-party [telemint README](https://github.com/TelegramMessenger/telemint)
and [TL-B description](https://github.com/TelegramMessenger/telemint/blob/main/telemint.tlb).
They describe item-integrated auction state, bid-time/deadline fields and
separate settlement messaging. Reading these sources does not establish a
deployed code hash or approved ABI. GitHub API revision lookup returned HTTPError;
an immutable raw-source fetch/digest was therefore not completed. No
upstream implementation source is copied into this repository.

## Decision

Use a separate binding containing the canonical NFT address, explicit asset type
(`username` or `number`) and independently supplied canonical public identifier.
Telemint's returned contract and NFT addresses must both equal that NFT, unlike
the distinct-address Getgems binding. A single matching provider-kind row is
required; empty results stay unavailable and multiple/wrong-kind rows fail closed.
This verifies provider facts against request context, not collection authority,
issuance, Fragment venue provenance or current ownership.

Normalize source names with existing identifier rules: usernames lowercase
without `@`, numbers digits without `+`. Compare against the explicit type/value.
Never classify numeric text into a number collection automatically. Missing
`token_name` remains null and cannot be filled from request context. Mismatched
names fail closed. Canonical names are public assets, not account/profile links.

Retain nullable hashes, raw creation/LT facts, source bid/min/max/initial-min
integer strings, exact string-valued `bid_ts` and a raw deadline. Amounts keep
the existing 38-digit bound. Bid timestamps use canonical uint32-seconds strings;
deadlines use the provider's nonnegative int32 range, deliberately narrower
than the TL-B uint32 field. Unsupported values fail closed. Creation/bid facts
after observation are rejected. Unit/scale, FX, royalties and next-bid arithmetic
remain unverified; source zero and null remain distinct.

Expose only indexed-record/name-match facts; `outcome` is always `unavailable`.
Past/future deadlines, zero/positive bids and missing auction data cannot create
an active/sold/assigned state, winner, bid count, refund or cancellation event.
Empty lookup results cannot remove existing state. LT/hashes do not establish
transaction/message identity, inclusion, finality, source freshness or ABI approval.
No canonical event, database, public route or profile lookup is added.

Exclude bidder, beneficiary, royalty-recipient, owner and profile identifiers,
nested NFT metadata, address books, bodies and media before serialization. No
bidder pseudonym is retained. Both source and normalized JSON boundaries reject
duplicate keys/consumed aliases and malformed/deep/oversized input. Normalized
objects reject all extra fields and require explicit nullable facts.

Three opt-in CLI flags supply independent context for one fixed-origin read.
The existing verified TLS 1.3, timeout/size and safe-error policies apply, without
redirects, retries, polling or bidder/metadata requests. Replay runs before
credential loading/client construction. A snapshot digest and semantic validation
check retained integrity; this is not signed provenance or a chain proof.

## Verification and remaining gates

Six synthetic variants cover username, number, missing name, zero bid, past
deadline and empty results. Tests cover canonical matches, numeric-username
ambiguity, private-field omission, exact numeric types, independent address/name
bindings, cancellation, safe failures, strict replay and rehashed tampering.
See [verification](../verification/2026-12-04-toncenter-telemint.md) and
[the runbook](../../ops/runbooks/toncenter-telemint.md).

Call timing and safe CLI status are available; persistent ingestion metrics,
alerts/dashboard and production budgets remain later service work. Live fixtures,
provider-schema pinning, approved deployed ABIs/code hashes, collection authority,
currency/lifecycle/finality evidence and the other Spike B/Phase 0 gates stay open.
