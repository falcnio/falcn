# Bounded TON account-code evidence

Phase 0 only. See [ADR 0018](../../docs/decisions/0018-provider-block-code-evidence.md).
This captures provider block/code agreement and never verifies deployment or
auction lifecycle. No public API or event publication is enabled.

Offline replay needs no credentials, client or source network access:

```powershell
go run ./services/ton-ingest/cmd/ton-sample -replay-code tests/fixtures/toncenter-code/matched_library.json
go run ./services/ton-ingest/cmd/ton-sample -replay-code tests/recorded/ton-code/2026-12-05-nft-code.json
```

For one authorized public NFT, pass its canonical lowercase raw address. Credentials
stay in the external file described in [source checks](source-checks.md); output
must be a new path. Capture/replay modes are mutually exclusive.

```powershell
go run ./services/ton-ingest/cmd/ton-sample -capture-code <canonical-public-NFT-address> -output <new-normalized-file.json>
```

Capture reads `/api/v3/masterchainInfo`, then POSTs only `address` and `seqno` to
`/api/v2/getAddressInformation`. Exactly two source calls are permitted. Existing
TLS 1.3, timeout, byte limits, key isolation, no-redirect/no-retry rules apply.
A returned block must match workchain -1, shard -9223372036854775808 and the
requested sequence/root. Missing/mismatched blocks or unsupported/malformed code
fail safely; do not retry without anchoring or weaken validation to obtain a sample.

Only active plus explicit `suspended=false` permits hashing. Frozen, uninitialized,
missing-code or missing-suspension samples retain unavailable facts. Unknown hashes
are unrecognized. Code supports one-root ordinary level-zero cells and type-2
library references only, up to 256 KiB/2,048 cells/1,024 depth. No library is fetched.
The root representation hash differs from both the BOC byte digest and any library
target hash. A match does not prove that a provider executed that code.

Saved records exclude code BOC, account data/storage, balance, original responses,
transaction bodies, owners and bidders. They retain the public NFT request address,
block coordinates, code-hash facts, call timing and pinned reference metadata.
CLI summaries omit those addresses/hashes and report false deployment verification,
unavailable outcome and zero source requests on replay. Never mark these records
fresh, final, sold or authoritative collection membership.

Validate JSON against [the closed schema](../../api/schemas/toncenter-code.schema.json)
and replay with Go. Go also verifies cross-field equality, exact catalog metadata,
timing and the normalized snapshot digest. Replay does not rehash raw code, since
it is absent; an attacker can replace a record and recompute its digest.

The [BOC vectors](../../tests/fixtures/ton-code-boc/README.md) describe the independent
development oracle. All fixture source calls remain disabled in tests and the
dedicated server. See [recorded evidence](../../tests/recorded/ton-code/README.md)
and [verification limits](../../docs/verification/2026-12-05-ton-code.md).
