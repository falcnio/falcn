# ADR 0020: Bounded provider block comparison

Status: accepted for Phase 0 Spike B evidence, not production provider selection.
Date: 2026-12-05. Plan: §6.3.1, §16, §18, §20.2/§20.4.

The user supplied a TonAPI credential for the planned provider comparison.
Store it in a separate owner-only external file without modifying the existing
Telegram/Toncenter credential configuration. Never place key material in shell
arguments, source, reports, archives or containers. Its lifetime/rotation remains
under the user's control. The development file is not a production custody system.

Add an opt-in three-read comparison: Toncenter v3 head, TonAPI head, then a
lookup at the lower observed head height through the provider with the higher
head. Equal heads use a TonAPI lookup. Compare root and file hashes only at that
common height; include both heads if they share that height. An observed head
difference is not provider lag: reads are sequential and deliberately paced.

Use fixed origins and operation paths only. Send TonAPI Bearer authorization only
to `tonapi.io`, Toncenter's `X-API-Key` only to `toncenter.com`. Require verified
TLS 1.3, 15-second socket timeout, 1 MiB response limit, strict duplicate/case/depth
checks and at least 4.2 seconds between requests. Stop on the first HTTP, rate,
transport or decode error. No retries, redirects, bursts, polling, automatic
failover, account/NFT lookup or arbitrary endpoint selection is introduced.

Normalize the precise API shard forms: Toncenter v3/TonAPI hexadecimal
`8000000000000000`, Toncenter v2 lookup signed decimal `-9223372036854775808`.
All represent the masterchain shard; require workchain -1 and an exact int32
sequence. Normalize 32-byte hex/base64 hashes into lowercase hex. A wrong returned
lookup height is unavailable, not a match. Unknown optional fields are discarded;
required missing or malformed fields stop capture.

Persist only closed block coordinates, call operation/requested height, UTC
timings, HTTP status and fixed error codes. No original response, account data,
creator/owner/bidder identity, balance, BOC or credential is retained. Partial
failure records preserve actual request count; successful comparison requires
exactly three calls. Seven synthetic cases cover both alignment directions,
equal heads, disagreement and early/lookup failures. Offline replay checks the
closed schema, order, timing, selected common height, hashes, derived facts and
snapshot digest without reading credentials or contacting providers.

The first live v3 response exposed the shard-format assumption and was retained
as unavailable. One bounded public-header diagnostic established the exact form;
a reviewed parser correction then allowed a new three-read sample. Never overwrite
the failed evidence or misreport these extra source reads as a three-call total.

Both providers matched block 109772527 in the corrected sample. TonAPI returned
200 to requests carrying the supplied credential, but these public endpoints
also support anonymous access: that does not prove the account tier or token
scope. Provider agreement is not chain/consensus proof. The normalized SHA-256
digest detects accidental changes and provides no source authentication.

No provider latency ranking, limit ceiling, sustained availability, ingestion SLO,
NFT/event equivalence or completed Spike B is established. Broader representative
measurements and the production `ChainSource` interface remain open. No public
route, event or storage migration is added.

Sources: [TonAPI authorization](https://docs.tonapi.io/tonapi),
[TonAPI first-party OpenAPI](https://github.com/tonkeeper/opentonapi/blob/master/api/openapi.yml),
[Toncenter v3 head](https://docs.ton.org/api/v3/blockchain-data/get-masterchain-info),
[Toncenter v2 lookup](https://docs.ton.org/api/v2/rpc/lookup-block).
The upstream OpenAPI review was against a mutable branch, not an immutable pin.
See [runbook](../../ops/runbooks/ton-provider-comparison.md) and
[verification](../verification/2026-12-05-ton-provider-comparison.md).
