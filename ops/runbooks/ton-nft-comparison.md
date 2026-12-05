# Bounded cross-provider NFT comparison

Phase 0 only. See [ADR 0022](../../docs/decisions/0022-cross-provider-nft-facts.md).
Use one independently observed public NFT, not an owner wallet or guessed gift
address. The two protected external provider files from
[provider comparison](ton-provider-comparison.md) are reused. Supply only file
paths for alternate credentials, never key values in arguments/source/reports.

```powershell
.\.venv\Scripts\python.exe ops/compare_ton_nft.py --capture <canonical-public-NFT-address> --output <new-normalized-file.json>
.\.venv\Scripts\python.exe ops/compare_ton_nft.py --replay tests/recorded/ton-nft-comparison/2026-12-05-ChillFlame-337.json
```

Inputs must be lowercase canonical raw mainnet addresses. The source parser also
accepts checksum-valid mainnet friendly addresses and normalizes them; testnet
friendly forms fail. Output must be new; invalid addresses and existing output
are rejected before credentials/network use. Replay ignores credentials and makes
zero source requests. No Telegram session/client is created by this tool.

The maximum budget is two fixed-origin HTTPS reads:

1. Toncenter GET `/api/v3/nft/items?address=<NFT>&limit=1&offset=0`.
2. After 4.2 seconds, TonAPI GET `/v2/nfts/<NFT>`, only if the first returned a
   usable item without explicit `init=false`.

Shared verified TLS 1.3, 15-second socket timeout and 1 MiB response budget apply.
No redirects, retries, pagination, media requests, owner/history queries or arbitrary
origins are exposed. Missing first item/uninitialized state/source error stops
after one request. HTTP 404 is recorded as unavailable, never as a removal event.
Preserve stopped evidence and investigate before any separate later capture.

Save only exact requested NFT, reported parent, source index/domain, code/data
hashes and separate nullable `initialized`/`provider_collection_verified` flags.
Every item must match the request. Contradictory nested parent facts fail closed.
Metadata, owner/bidder/original personal fields, sales, profiles, DNS, preview URLs
and raw bodies are excluded. No media is fetched or mirrored.

Toncenter's uint256 index stays a string. TonAPI's int64 integer is converted to
an exact decimal string, including a reported negative value. Compare indexes
only in the nonnegative shared int64 range. Missing or incompatible domains mean
unavailable comparison, not a fabricated zero or derived canonical index. Never
reinterpret the sign/low bits or treat an NFT index as a Telegram gift number.

The [closed schema](../../api/schemas/ton-nft-comparison.schema.json) validates
field types/nullable facts. Python also verifies precise domains/bounds, request
binding, one/two-call flow, timing/pacing, derived facts and snapshot digest.
Per-field matching requires both values to be available. Any comparable mismatch
is retained without selecting a winner; otherwise missing facts produce `partial`.
`matched`/`partial` exit 0 indicates a valid captured observation, not chain proof.
Unavailable/mismatch exits nonzero. `chain_verified` always remains false.

These current-index reads have no common requested block and do not establish
ownership, finality, freshness, collection authority, deployed code or sale state.
TonAPI's reported collection flag does not change that. Digests are unsigned;
replay cannot authenticate a provider. See [recorded evidence](../../tests/recorded/ton-nft-comparison/README.md)
and [verification limits](../../docs/verification/2026-12-05-ton-nft-comparison.md).
