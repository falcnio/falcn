# One bounded Toncenter/TonAPI block comparison

Phase 0 only. See [ADR 0020](../../docs/decisions/0020-bounded-provider-block-comparison.md).
This checks one common masterchain block and records request observations. It
does not complete Spike B or configure production failover.

Keep separate protected files outside the repository:

- Toncenter: `%LOCALAPPDATA%\Lochin\secrets\dev-credentials.json` (existing config).
- TonAPI: `%LOCALAPPDATA%\Lochin\secrets\tonapi-credentials.json` (owner-only ACL).

Linux defaults to `~/.config/lochin/secrets/`. The TonAPI file shape is:

```json
{"schema_version":1,"chain":{"provider":"tonapi","api_key":"TONAPI_KEY"}}
```

Replace only the external file's key to rotate the development credential;
preserve owner-only permissions. Supply no key values in command arguments,
reports, source archives or containers. These files are not a production KMS.
Existing Telegram/Toncenter credentials remain in their separate original file.

Install the existing development requirements, then capture to a new file:

```powershell
.\.venv\Scripts\python.exe ops/compare_ton_providers.py --capture --output <new-normalized-record.json>
```

`--tonapi-credentials` and `--toncenter-credentials` accept external file paths.
They reject paths inside the checkout after symlink resolution. An existing output
is refused before credentials or network use. Offline replay ignores credentials:

```powershell
.\.venv\Scripts\python.exe ops/compare_ton_providers.py --replay tests/recorded/ton-provider-comparison/2026-12-05-masterchain-aligned.json
```

The maximum is three reads, globally paced 4.2 seconds apart:

1. Toncenter GET `/api/v3/masterchainInfo`.
2. TonAPI GET `/v2/blockchain/masterchain-head`.
3. At the lower head's height, either TonAPI GET
   `/v2/blockchain/blocks/(-1,8000000000000000,<seqno>)`, or Toncenter POST
   `/api/v2/lookupBlock` with workchain -1, signed decimal shard and that seqno.

Each read uses a new verified TLS 1.3 connection, 15-second socket timeout and
1 MiB response ceiling. Request timings include fresh connection/TLS setup.
No redirects, retries, rate-limit probing, polling or arbitrary origins are allowed.
A failure ends capture immediately, persists a closed unavailable record and exits
nonzero. Match exits 0; mismatch/unavailable exits nonzero. Do not rerun until a
specific failure is understood; use a new path and retain prior evidence.

Toncenter v3 and TonAPI report the shard in hex, v2 lookup in signed decimal.
Normalize only these exact forms. Compare both root and file hashes at the common
height. Heads have different observation times; their sequence delta cannot rank
lag, freshness or provider quality. The tool makes no NFT/account/event requests.

The [closed schema](../../api/schemas/ton-provider-comparison.schema.json) excludes
original bodies, creator/owner/bidder fields, BOC, credentials and arbitrary data.
Python additionally checks exact call flow, requested/returned height, UTC ordering,
derived facts and normalized snapshot digest. A digest is not signed evidence and
does not authenticate a provider. `chain_verified` must remain false.

Replay reports zero source requests. Saved call counts include only their own run;
the [recorded README](../../tests/recorded/ton-provider-comparison/README.md) accounts
for the initial failed read and separate diagnostic as well. Public endpoint HTTP
200 with a Bearer header does not establish token scope or rate tier.
