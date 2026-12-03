# ADR 0006 — Asset facts and provider-reported inclusion before ownership events

Date: 2026-12-03. Status: accepted for the first Phase 0 TON wire slice.
Plan: §6.3, §7.7, §16, §18 and Spike B.

The Toncenter connectivity check did not validate any transfer decoder. Add a Go
adapter for one NFT transfer, its exact transaction and the provider's masterchain
head. Keep only public asset identifiers, hashes, logical time, execution flags
and inclusion metadata. Drop owner wallets, source/destination wallet values,
custom/forward payloads, message bodies, metadata and address books before any
fixture is serialized. A destination is represented only by whether it matches
the already-bound NFT account. Encryption and typed ownership payloads are still
required before retaining ownership data.

The transfer and transaction must agree on transaction hash, logical time, NFT
account and event time. Reject malformed consumed fields, duplicate JSON keys,
case aliases, oversized/deep JSON and mismatched transaction lookups. Unknown
optional upstream fields are discarded. Hashes normalize from checked 32-byte
hex/base64 representations; logical time stays an exact uint64 decimal string.

Define **inbound-message coordinate v1**: `msg_index=0` identifies the one inbound
message, only after its hash is present, destination matches the NFT account,
the TEP-62 transfer opcode matches, it is not bounced, and both source records
explicitly report non-aborted execution and the transaction explicitly reports
`emulated=false`. No index is taken from array order or
a missing field's zero value. Other message kinds/outgoing coordinates are not
implemented. TonAPI must use this same convention before real provider failover.

Finality here is **provider-reported masterchain inclusion**: an explicit positive
transaction `mc_block_seqno` must be at or below an observed masterchain head.
The inbound coordinate must already be verified. TON's protocol finality occurs
after masterchain commitment; this slice trusts the provider's indexed inclusion
metadata and does not validate Merkle proofs or validator signatures. Missing,
stale or inconsistent enrichment stays unavailable (`null`), never a fabricated
`pending` state. A streaming/pending source remains future work.

The first public projection did not retain the emulation flag; that field is
therefore explicitly unavailable in its fixture and its coordinates/finality
remain null. A second capture retains the explicit flag. No missing upstream
flag is backfilled with a guessed false value.

Reuse the existing provider-independent identity function, preserving distinct
pending/final IDs. These are candidate coordinate IDs, not published ownership
events. The existing canonical `Transfer` still requires ownership facts; this
new public-fact projection does not weaken that contract, implement a production
`ChainSource`, assign a global sequence, write history or create supersedes links.

The capture tool uses protected external credentials and exactly three bounded
read requests, with no redirects/retries. It refuses existing output files.
Recorded and synthetic fixtures are labeled separately and replay through a
closed schema, snapshot digest and deterministic enrichment checks. One generic
NFT sample does not establish Telegram gift mapping, on-chain share, sale/auction
ABIs, TonAPI compatibility, provider budgets or completion of Spike B.

Primary references:

- [Toncenter NFT transfer API](https://docs.ton.org/api/v3/nfts/get-nft-transfers)
- [Toncenter transaction API](https://docs.ton.org/api/v3/blockchain-data/get-transactions)
- [Provider wire models](https://github.com/toncenter/ton-index-go/blob/main/index/models.go)
- [TEP-62 transfer message](https://github.com/ton-blockchain/TEPs/blob/master/text/0062-nft-standard.md)
- [TON transaction and masterchain finality](https://docs.ton.org/foundations/messages/overview)
