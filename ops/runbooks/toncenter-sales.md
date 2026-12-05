# Phase 0 indexed fixed-price contract facts

This opt-in tool inspects one known Getgems sale contract through Toncenter.
It retains a typed asset-fact projection. It does not run a polling service or
publish canonical listings or sales. See [ADR 0014](../../docs/decisions/0014-indexed-sale-facts.md).

Replay requires no source credentials and performs no upstream requests:

```powershell
go run ./services/ton-ingest/cmd/ton-sample -replay-sale tests/fixtures/toncenter-sales/not_complete.json
go run ./services/ton-ingest/cmd/ton-sample -replay-sale tests/fixtures/toncenter-sales/complete.json
go run ./services/ton-ingest/cmd/ton-sample -replay-sale tests/fixtures/toncenter-sales/unknown.json
go run ./services/ton-ingest/cmd/ton-sample -replay-sale tests/fixtures/toncenter-sales/empty.json
```

The summary exposes status, indexed-record/completion facts and scope only.
`source_requests` is 0 for replay and 1 for successful capture;
`recorded_request_count` is the one request described by the bundle. Summaries
contain no asset addresses, prices, owners, bidders, raw metadata or API key.
The fixture values and timestamps are synthetic, not market observations.

For an explicitly selected real contract, use independently verified sale and
NFT addresses and the external credentials described in [source checks](source-checks.md):

```powershell
$saleContract = '<canonical raw sale contract address>'
$expectedNFT = '<independently verified canonical raw NFT address>'
go run ./services/ton-ingest/cmd/ton-sample -sale-contract $saleContract -sale-nft $expectedNFT -output '<new sanitized sample path>'
```

Do not run that example with fixture addresses. This checkpoint performed no
live sale capture. Keep credentials/sessions outside source archives, Docker
and version control; captured samples require review before committing them.
The output path must be new. Both address flags are required together, must
differ, and cannot be combined with another capture/replay mode.

One GET to `https://toncenter.com/api/v3/nft/sales` carries the exact contract
as `address`. The existing transport requires verified TLS 1.3, uses a
20-second timeout and caps the decoded response at 1 MiB. No redirects or
automatic retries occur. Failed, malformed, ambiguous or unsupported responses
return a safe unavailable summary with no raw body retained. A 429 may expose
a validated integer retry hint; missing hints stay null. Repeated failures
require source/schema investigation, not a silent fallback or tighter polling.

Retained optional fields are code/data hashes, raw creation timestamp,
last-transaction logical time, `is_complete` and exact integer-string
`full_price`. Price unit/scale, currency, fees and conversion remain unverified.
False/zero are observed source facts; missing values stay null. Unknown and
empty responses must not remove a listing. `is_complete=true` must not trigger
`sale.completed`: sold versus cancelled is unavailable. No transaction hash,
message index, finality, ABI approval or production freshness is inferred.

Owners, bidders, fee-recipient identities, message bodies, nested NFT metadata,
address books and media are excluded. Nothing is mirrored or fetched from
metadata URLs. The digest covers compact typed snapshot JSON, not the raw
source; replay also checks cross-field bindings, bounds, timestamps and facts.
It is an integrity check rather than authenticated provenance.

Run the README Go/Python checks and Linux race detector after parser changes.
The new source contract is `api/schemas/toncenter-sale.schema.json`; Go performs
additional cross-field/digest/uint64 checks beyond structural JSON Schema.
Use the isolated server project documented in [server testing](../server-testing.md)
for Docker/integrity checks. Approved ABI decoding, lifecycle/finality fixtures,
source metrics/alerts and measured production budgets remain later work.
