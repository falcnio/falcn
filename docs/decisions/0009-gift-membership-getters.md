# ADR 0009 — Check gift membership through anchored contract getters

Date: 2026-12-04. Status: accepted for the bounded Phase 0 membership slice.
Plan: §6.3.2, §6.3.4, §16, §18 and Spike B (§20.2).

Extend [the observed-address discovery slice](0008-observed-gift-chain-binding.md)
with a contract-getter consistency check. The indexed NFT and parent lookups in
ADR 0008 remain `provider_reported`; repeating those lookups does not test the
collection's own item-address getter. Begin with an already validated discovery
bundle, including its exact observed Telegram slug/address reference. Do not
guess an NFT address, parent, index or slug prefix.

Use at most three bounded provider reads: obtain a masterchain head from
Toncenter v3, then request `get_nft_data` on the saved NFT and
`get_nft_address_by_index` on the saved parent through the direct v2
`runGetMethod` endpoint. Request both getters with the same masterchain `seqno`.
This fixes the requested comparison height rather than comparing two unanchored
latest-state reads. The provider still supplies the head and executes the
methods; this is not an independently authenticated state or execution proof.

Before requesting the collection getter, require the direct item's initialized
state, exact index and normalized parent address to agree with the saved
indexed evidence. Missing or contradictory prerequisites stop the sequence;
never substitute current indexed metadata, Telegram's gift number or another
collection. Pass the direct item index to the parent getter without conversion
through binary floating point or a machine-sized integer. Retain it as an exact
unsigned uint256 decimal string. The collection's non-sequential
`next_item_index="-1"` sentinel is unrelated to this item index and is never a
getter argument or a supply estimate.

A successful parent getter must return the same normalized NFT address as the
saved reference. The typed outcome distinguishes `matched`, `mismatch` and
`unavailable`. An unobserved or unsupported value cannot establish a match or
mismatch. A successfully decoded explicit `addr_none`, however, contradicts
the saved bound parent or NFT address and yields a mismatch. A direct item
that is not initialized remains unavailable. A mismatch identifies inconsistent
observations at this boundary, not a conclusion about fraud, owner identity or
token authenticity. Non-successful contract exits and unsupported stack shapes
cannot become a match.

Retain only the embedded prior public discovery evidence, head anchor, selected
initialization/index/address facts, numeric getter exit codes and bounded call
metadata required for replay. Exclude owner addresses, item content, raw TVM
stacks, BoC payloads, arbitrary response bodies and exception text from persisted
bundles and terminal output. The parser must discard personal fields before
serialization. No Telegram login, metadata URL fetch, artwork download or
personal-data persistence is introduced.

Keep authentication on the existing fixed Toncenter HTTPS host with its header
key from the protected external configuration. Use the shared 20-second HTTP
timeout and 1 MiB response limit, reject redirects and make no application
retry. A valid observation writes a new immutable evidence file; offline replay validates
closed typed data, linkage, digests, call order and derived outcomes without
credentials. The terminal reports aggregate outcome/reason and call count only.

The result establishes contract-getter agreement at the provider-requested
height for this one observed gift. It does not establish cryptographic inclusion,
validator signatures, independently reproduced execution, provider independence
or current owner state. It does not modify existing indexed evidence or publish
an ownership/finality event. TonAPI comparison, broader gift mapping, general
name-to-slug parsing, approved sale/auction/P2P ABIs, on-chain share and the other
Phase 0 gates remain open. No live result or timing is asserted by this decision.

Operational commands and interpretation are in
[the membership runbook](../../ops/runbooks/gift-membership.md).

Primary references:

- [NFT item and collection getter contracts, TEP-62](https://github.com/ton-blockchain/TEPs/blob/master/text/0062-nft-standard.md)
- [TON collection-membership verification](https://docs.ton.org/contracts/standard/tokens/nft/verify)
- [Direct runGetMethod requests and masterchain seqno](https://docs.ton.org/api/v2/run-method/run-get-method)
