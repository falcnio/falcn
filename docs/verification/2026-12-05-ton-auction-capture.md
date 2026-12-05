# Block-bound auction getter — 2026-12-05 verification

Scope: Phase 0 Spike B on `codex/gift-membership-getters`, baseline `0dbf2ba`
plus preserved uncommitted work. Requirements/applied migrations are unchanged.
No public route, event publication, persistent ingest or production deployment.
See [ADR 0019](../decisions/0019-block-bound-auction-getter.md).

## Source contract and live evidence

Reviewed the [official runGetMethod contract](https://docs.ton.org/api/v2/run-method/run-get-method):
optional int32 masterchain `seqno`, read-only execution and returned `block_id`.
The immutable catalog fixes the allowed method and numeric layout. The existing
code hash, account-state and privacy boundaries precede the live getter.

Exactly three authorized reads sampled the same public catalog NFT used by the
earlier code sample. Both POST bodies carried that account and requested sequence
**109769577**; getter arguments were an empty stack. Observations:

| Read | Completion UTC | Elapsed ms |
|---|---|---|
| V3 masterchain head | 2026-12-05T03:43:17.0626485Z | 374.15 |
| V2 account code | 2026-12-05T03:43:17.1937167Z | 130.42 |
| V2 auction getter | 2026-12-05T03:43:17.3420059Z | 147.56 |

Code matched the pinned `TelegramGiftNftItem` library-reference cell. Code/getter
blocks agreed on workchain, shard, sequence, root and file hash. No library was
fetched or resolved. The getter returned **exit 219**, retained as
`no_auction_reported` and four null numeric values. Deployment verification stays
false and outcome unavailable. This is narrow no-auction response compatibility;
successful live numeric output and other contract families remain unmeasured.
It cannot establish a sale, cancellation, active state, winner or listing removal.

[The normalized record](../../tests/recorded/ton-auction-capture/2026-12-05-nft-auction.json)
has snapshot digest `e7222109ebd3c94ead7b6a0cdd12a5c9830b31e11c03c091e7a2e518ae12b735`.
Its nested code digest is `ae56146079dd73b0122de88fda79b1f689f2a35d0450ef84c5589b7a16f325c0`.
Raw code/stack/response, storage, balance, transaction identity, original personal
fields and bidders are absent. Only public asset context, block/hash facts,
numeric state and call metadata remain. Offline replay passed with zero source
requests. These digests are not signed; replay cannot authenticate the provider,
rehash discarded raw code or reexecute discarded state. Account/method are request
context because the provider does not echo them. No state/consensus/deployment
proof, finality, freshness, currency scale or ingestion SLO is claimed.

## Windows verification

Go 1.26.11, windows/amd64, Intel Core i5-12400, 12 logical CPUs. Passed:

```powershell
go vet ./...
go test -count=1 -cover ./...
.\.venv\Scripts\python.exe -m unittest discover -s tests/contract -q
.\.venv\Scripts\python.exe ops/verify_ton_abi.py
.\.venv\Scripts\python.exe ops/telegram_schema_watch.py verify
.\.venv\Scripts\python.exe ops/telegram_schema_watch.py verify --watchlist api/upstream/telegram-auction-watchlist.json --pin api/upstream/telegram-auction-schema-pin.json
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 -version
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
go run ./services/ton-ingest/cmd/ton-sample -replay-auction-capture tests/recorded/ton-auction-capture/2026-12-05-nft-auction.json
git diff --check
git diff --exit-code -- lochin-project-plan.md ops/postgres
```

All **149 Python contracts**, including actual gateway/HTTP/OpenAPI, passed.
Toncenter statement coverage is **92.0%**, ton-sample 71.2%. Formatting,
TON/Telegram pins and whitespace checks passed. Govulncheck v1.10.0 found no known
vulnerabilities using the database updated `2026-12-04T21:12:45Z`; this is not an
independent security audit. No dependency or CI workflow changed in this slice.

Tests cover nine synthetic states plus the recorded sample, privacy poisoning,
exact amount/sentinel retention, null failures, two/three fixed call budgets,
code-skip gates, same requested account/height/method, returned block/file-hash
mismatches, safe 429/malformed/cancellation errors, no retries/fallback, dataset
binding, clock/endpoint/digest/rehashed semantic tampering and proof/outcome rejection.
The self-contained schema's embedded code contract is checked against its original
source schema to detect drift. No credentials or live network are used by tests.

```powershell
go test ./libs/toncenter -run '^$' -bench '^BenchmarkDecodeBoundAuctionGetter$' -benchmem -benchtime=200x
go test ./libs/toncenter -run '^$' -fuzz '^FuzzBoundAuctionGetter$' -fuzztime=5s -parallel=2
```

The 200-iteration synthetic decode benchmark measured **129,866 ns/op,
43,051 B/op, 1,269 allocs/op**, including code-bundle validation. The two-worker
five-second fuzz smoke run passed with **20,814 executions**. Neither establishes
sustained fuzz coverage or production/provider/TLS/storage latency. The three live
request timings above are single observations, not percentiles or rate limits.

## Dedicated Linux/Docker verification

Authorized target: `ubuntu@63.185.87.94`, `/home/ubuntu/lochin-testing`, isolated
Compose project `lochin-testing`. Strict known-host checking/hybrid-only SSH;
keys, source credentials and sessions stay outside archives and containers.
The explicit allow-list contains **270 files**, **247 non-doc files**, SHA-256
`fa414e304f7e20dabe21b6dfefef250bde4e899037d553e0ed325c3e45aedb24`.
See [exact source manifest](2026-12-05-ton-auction-capture-manifest.json) and
[runner](2026-12-05-ton-auction-capture-server.sh). Historical verification files,
node_modules and secrets are excluded. The server performs saved replays only,
with no live provider requests or source credentials.

Verification ran from `2026-12-05T03:46:47Z` to `2026-12-05T03:49:38Z` and
exited **0**. The foreground SSH command returned 0 too. Linux AMD64 resources:
2 CPUs, 7,816 MiB RAM, no swap. The [retained server log](2026-12-05-ton-auction-capture-server.txt)
has SHA-256 `630911e04723f5551c6262ca56a7f1485990bf99c1764cd04628567b2c6445fb`
and confirms:

- All 270 source-file hashes, the TON reference verifier and both Telegram pins
  passed. Go 1.26.11/govulncheck v1.10.0 found no known vulnerabilities using the
  database updated `2026-12-04T21:12:45Z`.
- All **149 Python contracts**, including actual HTTP/OpenAPI and recorded
  evidence checks, passed. Nine synthetic CLI replays plus the recorded sample
  each reported zero source requests and false deployment verification.
- Go vet and `go test -race -count=1 ./...` passed in a network-disabled SDK
  container. Docker builds and bundled fixture-based Go checks passed.
- Foundation HTTP probes, rollback-only existing-database constraints,
  fresh-database migration replay and deployed synthetic-source contracts passed.
  No data volume was reset or applied migration modified.
- All eight services were running with published ports on `127.0.0.1` only.

All 270 packaged local files matched their hashes after the server run. Final
documentation updates followed; all 247 non-doc packaged files were checked again
unchanged. Documentation links and whitespace checks passed. The temporary
remote archive/manifest/runner copy and extracted SDK were removed. The local
owner-only key copy, source package and their empty directories were removed;
the original external SSH key is unchanged. No source credentials were uploaded.

## Remaining gates

Successful live numeric/active auction samples, other contract families, library
execution and cryptographic account/code/chain proofs, complete lifecycle/P2P
decoding, currency evidence, metrics/alerts/dashboard and representative sustained
provider budgets/comparison remain open. All six Phase 0 spikes remain open.
