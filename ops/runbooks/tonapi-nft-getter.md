# One TonAPI public NFT getter

Phase 0 only; see [ADR 0023](../../docs/decisions/0023-tonapi-public-nft-getter.md).
Start with an independently observed canonical public NFT, its exact uint256
index and expected canonical parent. Do not use TonAPI's signed int64 indexed
value as the full index. Preserve that separate source observation unchanged.

```powershell
go run ./services/ton-ingest/cmd/tonapi-sample -nft <canonical-NFT> -expected-index <exact-uint256-string> -expected-collection <canonical-parent> -output <new-normalized-file.json>
go run ./services/ton-ingest/cmd/tonapi-sample -replay tests/recorded/tonapi-nft-getter/2026-12-05-ChillFlame-337.json
```

Default credentials are the separate protected external
`%LOCALAPPDATA%\Lochin\secrets\tonapi-credentials.json`, or
`~/.config/lochin/secrets/tonapi-credentials.json`. Use `-credentials` only for
an external provider-bound file path; never put key material in arguments/source/
reports. Existing outputs and invalid/mixed bindings are rejected before network.
Replay initializes no client and reads no credentials.

Capture makes exactly one GET to
`https://tonapi.io/v2/blockchain/accounts/<NFT>/methods/get_nft_data`, with no query
arguments. Verified TLS 1.3, 20-second total client timeout and 1 MiB response cap;
no redirect, retry, automatic polling, failover, media, library or code/storage read.
HTTP/transport/decode failures return a safe unavailable summary without saving
a raw/partial body. A valid getter failure can be saved with null public fields.
CLI exit 0 means valid capture/replay, including unavailable/mismatch observations;
inspect `status`/`reason` before drawing conclusions.

Select only result slots 0–2. Owner/content slots 3–4 and `decoded` enrichment
are never interpreted or retained. The parent accepts only the existing one-cell
ordinary address BOC forms with exact bits/index/CRC; unsupported forms fail closed.
No library resolution or arbitrary cell execution occurs locally.

The [closed schema](../../api/schemas/tonapi-nft-getter.schema.json) enforces public
shape/nullable state. Go also validates canonical bindings, exact uint256 bounds,
TVM flags, expected agreement, UTC timings and digest. The method/account are
request context, not echoed/authenticated source identity. No common block, state/
consensus proof, finality, freshness, deployed ABI or membership authority is added;
`chain_verified=false` remains mandatory. Expected facts may be older observations.

Summaries omit addresses/indexes, report one captured request or zero on replay.
Saved output contains public NFT/parent/index facts only, no owner, original personal
fields, bidder, raw stack/BOC, metadata/media or credentials. The unsigned digest
does not authenticate a provider. See [recorded sample](../../tests/recorded/tonapi-nft-getter/README.md)
and [verification](../../docs/verification/2026-12-05-tonapi-nft-getter.md).
