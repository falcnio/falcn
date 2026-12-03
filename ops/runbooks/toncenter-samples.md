# Phase 0 Toncenter NFT samples

This is a public-fact decoder and replay tool, not live ownership ingestion.
It needs the existing external development configuration described in
[source checks](source-checks.md). The key is sent only to `toncenter.com`.
No credential/session file is copied to containers, fixtures or source control.

```powershell
go run ./services/ton-ingest/cmd/ton-sample -output tests/recorded/toncenter/2026-12-03-nft-transfer.json
go run ./services/ton-ingest/cmd/ton-sample -replay tests/recorded/toncenter/2026-12-03-nft-transfer.json
```

The output must be new. Capture requests one latest NFT transfer, looks up its
transaction by exact hash and NFT account, and reads `/api/v3/masterchainInfo`.
Each request has a 20-second timeout and a 1 MiB decoded-response ceiling.
Redirects, automatic retries and raw error-body logs are disabled. Rate-limit
errors expose only status and a valid integer retry hint; absent hints stay null.

The fixture contains typed NFT/collection addresses, hashes, exact logical time,
execution flags, inbound-match evidence and provider-reported masterchain
inclusion. Owner wallets, arbitrary destinations, payloads/comments, message
bodies, address books, metadata and account state are absent. No media is fetched.

Index 0 is assigned only to a verified, explicitly non-emulated TEP-62 inbound
message; it is not a missing field default. Finality is `final` only with provider-reported masterchain
inclusion. Missing evidence is null, and no pending observation is invented.
The snapshot digest and replay validate retained facts; they are not a signed or
trustless blockchain proof. See [ADR 0006](../../docs/decisions/0006-toncenter-transfer-evidence.md).

Go tests exercise private-field omission, large logical times, duplicate/case
aliases, enrichment mismatches, pending/final identity, bounded calls, errors,
redirects and cancellation. The Python contract suite checks all committed
synthetic/recorded bundles against the closed JSON Schema. Standard verification
commands remain in the README; Linux additionally runs the race detector.

The initial recorded NFTs are generic. The [gift discovery workflow](gift-discovery.md)
adds an exact observed NFT filter and a linked gift-transfer sample. Neither
workflow infers a beneficial owner, sale/auction ABI, venue, on-chain share,
rate budget or production freshness.
