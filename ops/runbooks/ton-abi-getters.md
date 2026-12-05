# Pinned TON auction ABI references and offline getter replay

This slice pins protocol references and selects numeric getter results. It
does not verify deployed account code, perform RPC calls or publish events.
See [ADR 0017](../../docs/decisions/0017-ton-abi-reference-and-getter.md).

```powershell
.\.venv\Scripts\python.exe ops/verify_ton_abi.py
go run ./services/ton-ingest/cmd/ton-sample -replay-auction-getter tests/fixtures/ton-auction-getters/telemint.json
go run ./services/ton-ingest/cmd/ton-sample -replay-auction-getter tests/fixtures/ton-auction-getters/gift_v1.json
go run ./services/ton-ingest/cmd/ton-sample -replay-auction-getter tests/fixtures/ton-auction-getters/gift_v2_pending.json
go run ./services/ton-ingest/cmd/ton-sample -replay-auction-getter tests/fixtures/ton-auction-getters/zero.json
go run ./services/ton-ingest/cmd/ton-sample -replay-auction-getter tests/fixtures/ton-auction-getters/no_auction.json
go run ./services/ton-ingest/cmd/ton-sample -replay-auction-getter tests/fixtures/ton-auction-getters/failed.json
```

Both commands are offline. Replay precedes credential/client construction and
cannot be mixed with another source mode. Its summary contains dataset, status,
zero source requests, unavailable outcome and false deployment verification.
It emits no bids, addresses, code hashes, bidder identifiers or source bodies.

The library `DecodeAuctionGetter` accepts a raw getter response in memory and
an explicit canonical code hash. Only hashes present in the embedded reference
can select the pinned five-slot layout. Slot 0 is never decoded or retained.
Slots 1–4 yield exact 120-bit bid/minimum strings and uint32 times. No public
raw-response import/capture command is enabled. The default dataset is
`unattributed-ton-auction-getter-v1`; it must not be relabeled recorded/live.

Source exit 219 yields `no_auction_reported` with null fields. Other failed
getters remain unavailable, also with null fields. Successful zero values stay
zero. The `4294967295` deadline remains a raw sentinel, not an event time or
proof of a pending/active/ended auction. Missing/failure results cannot remove
stored state. Currency conversion, fee arithmetic, winners, assignment,
settlement, source freshness and pending/final event identity remain unavailable.

The metadata snapshot is at `api/upstream/ton-telemint/`. Four files retain their
exact upstream bytes and MIT license. Python checks source/file hashes, TOML
selection, method/reply layout, private slot placement and error code. Go checks
the compiled pin digest and source-file hashes. Unknown hashes fail closed;
there is no provider-type/name/opcode fallback or mutable global registry.

To update the reference, resolve an explicit official Git revision, retrieve
only the selected metadata/interfaces/license and review the getter layout and
hash mappings. Do not copy account storage, real message bodies or bidder data.
Update pin/file hashes, the compiled `auctionCatalogPinSHA256`, reference schema
constants and fixtures together, then run the offline verifier and README
Go/Python/Linux race checks. Preserve old verification evidence. There is no
automatic approval or latest-branch fetch during builds/replay.

A known catalog hash is caller context, not proof of code deployed at an
account/height. That requires a separately implemented anchored code/proof
path before live RPC integration or event decoding can be approved. Current
samples explicitly require `deployment_verified=false`. No public route or
production ingest metric/dashboard is introduced by this offline tool.
Docker checks use the isolated [test server](../server-testing.md).
