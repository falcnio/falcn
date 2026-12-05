# Block-bound numeric auction getter sample

Phase 0 evidence only; see [ADR 0019](../../docs/decisions/0019-block-bound-auction-getter.md).
This combines the existing code-hash sample and numeric getter decoder without
claiming deployment, lifecycle, ownership, finality or freshness.

Offline replay initializes no client and reads no credentials:

```powershell
go run ./services/ton-ingest/cmd/ton-sample -replay-auction-capture tests/fixtures/ton-auction-capture/observed.json
go run ./services/ton-ingest/cmd/ton-sample -replay-auction-capture tests/recorded/ton-auction-capture/2026-12-05-nft-auction.json
```

To sample one authorized public NFT, supply its canonical lowercase raw address
and a new output path. Keep credentials in the external protected file described
in [source checks](source-checks.md). Never put keys in arguments, source or output.

```powershell
go run ./services/ton-ingest/cmd/ton-sample -capture-auction-getter <canonical-public-NFT-address> -output <new-normalized-file.json>
```

Capture/replay modes are mutually exclusive. Existing output files are refused
before credentials or network use. Existing TLS 1.3, byte/deadline, fixed-origin,
no-redirect/no-retry policies apply. Source request budget:

1. GET `/api/v3/masterchainInfo`.
2. POST `/api/v2/getAddressInformation` for that account and masterchain sequence.
3. Only for explicit active/nonsuspended catalog-matched code, POST
   `/api/v2/runGetMethod` with that same account/sequence, the pinned fixed method
   and empty stack. Code-skip conditions stop after two reads.

Code and getter returned blocks must agree on workchain -1, shard
-9223372036854775808, sequence and root; present file hashes must not contradict.
Missing/malformed/mismatched blocks, invalid numeric output or transport errors
return no capture bundle. Never fall back to current state or repeatedly probe
other assets to obtain a successful auction sample. The account/method are not
echoed by the provider and remain request context.

Only numeric getter slots 1–4 are selected; bidder slot zero is never decoded or
persisted. Bids/minimums remain exact uint120 strings, timestamps uint32 and raw
deadline sentinels unchanged. Exit 219 reports no auction and keeps all four
numeric fields null; other failures are unavailable too. This cannot establish a
sale, winner, active auction or removal event. Do not infer native currency units.

The [closed schema](../../api/schemas/ton-auction-capture.schema.json) validates
shape, nullable fields, call counts and dataset/state branches. Go additionally
validates both digests, exact catalog mapping, cross-block/file-hash equality,
timestamps and uint120 limits. Neither normalized digest authenticates the source;
raw code and stacks are deliberately absent. Libraries are never fetched.

Saved records exclude storage/data, balances, raw response/code/stack, transaction
IDs and all original personal/bidder fields. Only the public asset request address,
block/hash facts, selected numeric state and call metadata remain. Summaries omit
addresses/hashes, report two or three captured requests and zero on replay, and
always require false deployment verification and unavailable outcome.

The [recorded sample](../../tests/recorded/ton-auction-capture/README.md) covers
only exit 219. Successful numeric responses have synthetic coverage; live active
auction behavior remains unmeasured. See [verification](../../docs/verification/2026-12-05-ton-auction-capture.md).
