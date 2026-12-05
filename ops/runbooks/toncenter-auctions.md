# Phase 0 indexed Getgems auction facts

This opt-in tool projects one known auction contract's asset facts. It does not
place bids, poll accounts, identify bidders or publish auction/sale events.
See [ADR 0015](../../docs/decisions/0015-indexed-auction-facts.md).

Offline replay needs no credentials and performs no provider calls:

```powershell
go run ./services/ton-ingest/cmd/ton-sample -replay-auction tests/fixtures/toncenter-auctions/not_ended.json
go run ./services/ton-ingest/cmd/ton-sample -replay-auction tests/fixtures/toncenter-auctions/ended.json
go run ./services/ton-ingest/cmd/ton-sample -replay-auction tests/fixtures/toncenter-auctions/canceled.json
go run ./services/ton-ingest/cmd/ton-sample -replay-auction tests/fixtures/toncenter-auctions/zero_bid.json
go run ./services/ton-ingest/cmd/ton-sample -replay-auction tests/fixtures/toncenter-auctions/unknown.json
go run ./services/ton-ingest/cmd/ton-sample -replay-auction tests/fixtures/toncenter-auctions/empty.json
```

The summary contains status, indexed-record/end-flag state, scope and request
counts. `source_requests` is 0 for replay and 1 for successful capture;
`recorded_request_count` describes the single request represented by the bundle.
Addresses, bids, owner/bidder details and credentials are absent from summaries.
Checked-in values/timestamps are invented test facts, not market observations.

For an explicitly selected real Getgems auction, independently verify its
distinct contract/NFT binding and use the external configuration described in
[source checks](source-checks.md):

```powershell
$auctionContract = '<canonical raw Getgems auction contract address>'
$expectedNFT = '<independently verified canonical raw NFT address>'
go run ./services/ton-ingest/cmd/ton-sample -auction-contract $auctionContract -auction-nft $expectedNFT -output '<new sanitized sample path>'
```

This checkpoint performed no live auction capture. Do not use fixture addresses
as live targets. Credentials/sessions stay outside archives, containers and
version control. Review sanitized samples before committing them. Output paths
must be new. Both auction address flags are required together and cannot be
mixed with fixed-price, transfer, gift-discovery, membership or replay modes.

One GET to `https://toncenter.com/api/v3/nft/sales` supplies only the exact
contract `address` query. The existing verified TLS 1.3 client has a 20-second
timeout and 1 MiB decoded-response limit. Redirects/retries and metadata/media
fetching are disabled. Multiple rows, wrong bindings/kinds or malformed facts
fail closed. Failed/decode/cancelled requests return no successful bundle or raw
body. A 429 may expose a validated integer retry hint; investigate source/schema
failures before attempting again.

Last/min/max bids remain exact source integer strings. Currency, scale, FX,
fees and next-bid arithmetic remain unverified. Source timestamps use nonnegative
uint32 seconds; unsupported values fail closed. Creation/last-bid facts cannot
be later than observation. Deadlines may be future, past or zero and never
imply active/ended state or freshness.

`end_state` reflects only nullable `end_flag`; `is_canceled` remains an independent
provider flag. Missing/contradictory flags, zero bids and elapsed deadlines must
not create winners, settlements, bid counts, refunds, canonical cancellations,
transaction/message coordinates or finality. Empty lookups cannot remove stored
auctions/listings. Hashes are observations, not ABI approval or proof. No event,
durable state or public route is updated by this source-contract foundation.

Bidder/owner/seller/beneficiary/fee-recipient identities, nested NFT metadata,
address books and message bodies are excluded before serialization. Digests
cover compact typed snapshot JSON. Go also validates bindings, uint64 bounds,
timestamps and recomputed facts beyond structural JSON Schema. Digests do not
authenticate source provenance.

Run README Go/Python checks and Linux race after changes. The source contract
is `api/schemas/toncenter-auction.schema.json`. Docker checks use the isolated
[test server](../server-testing.md). Call timing is retained in bundles;
daemon metrics/alerts/dashboard, live compatibility, schema pinning, approved
ABI/code hashes, lifecycle/finality and sustained budgets remain open.
