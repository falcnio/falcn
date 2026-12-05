# Phase 0 indexed telemint asset facts

This opt-in tool checks a known NFT's indexed telemint facts against an
independently supplied public name/type. It does not place bids, identify
bidders, link numbers to Telegram accounts or publish ownership/settlement
events. See [ADR 0016](../../docs/decisions/0016-indexed-telemint-facts.md).

Offline replay needs no credentials and performs no provider calls:

```powershell
go run ./services/ton-ingest/cmd/ton-sample -replay-telemint tests/fixtures/toncenter-telemint/username.json
go run ./services/ton-ingest/cmd/ton-sample -replay-telemint tests/fixtures/toncenter-telemint/number.json
go run ./services/ton-ingest/cmd/ton-sample -replay-telemint tests/fixtures/toncenter-telemint/missing_name.json
go run ./services/ton-ingest/cmd/ton-sample -replay-telemint tests/fixtures/toncenter-telemint/zero_bid.json
go run ./services/ton-ingest/cmd/ton-sample -replay-telemint tests/fixtures/toncenter-telemint/past_deadline.json
go run ./services/ton-ingest/cmd/ton-sample -replay-telemint tests/fixtures/toncenter-telemint/empty.json
```

Summaries contain status, indexed-record/name-match facts, unavailable outcome,
scope and counts. `source_requests` is 0 for replay and 1 for successful capture;
`recorded_request_count` describes the single request represented by a bundle.
Names, NFT addresses, bids, wallets and credentials are omitted from summaries.
Fixture values and timestamps are synthetic, not market observations.

For a selected real asset, first independently verify its NFT/type/name context
and use the external configuration described in [source checks](source-checks.md):

```powershell
$telemintNFT = '<canonical raw NFT and auction contract address>'
$assetKind = 'username' # or number
$assetValue = '<canonical public collectible identifier>'
go run ./services/ton-ingest/cmd/ton-sample -telemint-nft $telemintNFT -telemint-kind $assetKind -telemint-value $assetValue -output '<new sanitized sample path>'
```

All three telemint flags are required together and cannot be mixed with other
capture/replay modes. Expected usernames must be lowercase without `@`; expected
numbers must be unformatted digits beginning `888`, without `+`. Shape validation
does not prove issuance or collection membership. Numeric usernames remain
usernames when that type was independently supplied. Output must be new.

This checkpoint made no live telemint capture. Do not use fixture NFT addresses
as live targets. Credentials/sessions stay outside source archives, containers
and version control. Review sanitized samples before committing them.

One GET to `https://toncenter.com/api/v3/nft/sales` supplies the exact NFT as
`address`. Both returned contract and NFT must match; no separate sale contract
is substituted. The existing verified TLS 1.3 transport uses a 20-second timeout
and 1 MiB decoded-response cap, no redirects/retries or metadata/media requests.
Wrong names, addresses, kinds, multiple rows or malformed facts fail closed.
Cancellation/failures return no successful bundle or raw body. A 429 may expose
a validated integer retry hint. Investigate source/schema errors before retrying.

Missing public names and other optional facts stay null. Exact bid strings use
at most 38 digits; `bid_ts` stays a canonical uint32-seconds string, while the
raw deadline is in the provider's nonnegative int32 range. Creation/bid times
cannot be after observation. Currency/scale, FX, royalty and next-bid calculations
are unverified. Zero is observed data, not an inferred bid count or freshness.

`outcome` always remains unavailable. Deadlines and bids establish neither
active/ended/sold status nor winners, ownership, assignment, refunds, finality,
event coordinates or collection/Fragment provenance. Empty lookups cannot remove
stored state. No profile/account lookup, event write or public route is enabled.
Bidder/beneficiary/royalty-recipient/owner/profile identities, nested NFT metadata,
address books, message bodies and media are excluded before serialization.

The digest covers compact typed snapshot JSON; Go also checks cross-field
bindings, numeric bounds, observation times and recomputed facts beyond the
structural JSON Schema. Digests do not authenticate source provenance. Run the
README Go/Python checks and Linux race after changes. Contract:
`api/schemas/toncenter-telemint.schema.json`. Docker tests use the isolated
[test server](../server-testing.md). Live compatibility, schema pinning, deployed
ABI approval, collection authority, lifecycle/currency evidence, daemon metrics/
alerts/dashboard and sustained budgets remain open.
