# ADR 0022: Cross-provider NFT asset facts with explicit index domains

Status: accepted for bounded Phase 0 compatibility evidence.
Date: 2026-12-05. Plan: §6.3.1–6.3.4, §7.2/§7.7, §16, §18, §20.2/§20.4.

Head timing/hash comparisons do not establish NFT endpoint compatibility. Add an
opt-in comparison for one independently supplied canonical public NFT address.
Read Toncenter's exact one-item query, then TonAPI's exact item endpoint, with
4.2-second pacing and at most two requests. Stop before the second read on a
source error, no indexed item or explicit Toncenter uninitialized state. Never
follow redirects, retry, paginate, fetch media or expand to owner/account history.

Reuse the fixed-origin TLS 1.3 transport/auth routing through a shared projection
function. Select only NFT address, reported parent address, source index/domain,
code/data hashes and separate nullable source flags. Bind every returned item to
the exact requested NFT. Normalize mainnet raw/friendly addresses with the existing
CRC16 parser; CLI inputs must already be canonical raw addresses. A contradictory
nested Toncenter parent fails closed. Unknown optional fields are discarded.

Toncenter indexes are exact unsigned 256-bit decimal strings. TonAPI's reviewed
OpenAPI defines `index` as a signed int64 JSON integer. Preserve both exact source
values as decimal strings with explicit `uint256`/`int64` domains. Compare indexes
only when the Toncenter value fits nonnegative int64 and the TonAPI value is
nonnegative. Otherwise report index agreement unavailable. Never truncate, take
low bits, reinterpret a sign, equate the value to a Telegram serial or use it as a
canonical item ID/coverage denominator. Invalid present values fail projection;
missing values remain null. The source flag `verified` is not `initialized` or
cryptographic chain verification; retain each flag separately without inferring
the missing counterpart.

Address-bound parent/code/data-hash agreements are per-field observations. Missing
facts produce a partial result. Comparable disagreements are retained as source
observations, without selecting a winner or deriving sale/removal/ownership state.
The endpoints are current indexes without a shared requested block, so even data-
hash disagreement may reflect different observation times/state. No collection
authority, finality, freshness or deployment proof is established. Always require
`chain_verified=false`.

Closed Python/JSON contracts validate shape, one/two-call flow, source domains,
exact integer bounds, request binding, UTC ordering/pacing, derived facts and
normalized snapshot digest. Replay reads no credentials and makes no source
requests. CLI summaries omit public asset addresses, hashes and index values.
The unsigned digest detects normalized changes but cannot authenticate providers.

Owner, original sender/recipient/message, bidder, sale/beneficiary, metadata, DNS,
profile, previews, artwork URLs and raw bodies are excluded before persistence.
The address parser is reused without constructing a Telegram client. Separate
owner-only external credentials stay outside source/archives/containers.

Nine synthetic cases and one recorded gift sample exercise this boundary. The
live sample agreed on NFT/parent/code/data hashes while TonAPI reported a negative
int64 index and Toncenter the full uint256 index. The overall result is partial;
no conversion was attempted. This establishes narrow indexed-fact compatibility,
not complete NFT/event equivalence, coverage or Spike B completion.

Sources: [TonAPI NFT service](https://docs.tonapi.io/tonapi/rest-api/nft),
[first-party OpenAPI NftItem](https://github.com/tonkeeper/opentonapi/blob/master/api/openapi.yml),
and the existing [Toncenter discovery boundary](../../libs/toncenter/discovery_client.go).
The upstream OpenAPI review used a mutable branch, not an immutable pin.
See [runbook](../../ops/runbooks/ton-nft-comparison.md) and
[verification](../verification/2026-12-05-ton-nft-comparison.md).
