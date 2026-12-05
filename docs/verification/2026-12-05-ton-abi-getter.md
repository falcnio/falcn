# Pinned TON ABI reference and numeric getter — 2026-12-05 verification

Scope: Phase 0 Spike B reference/replay work on `codex/gift-membership-getters`,
baseline `0dbf2ba` plus preserved uncommitted changes. No live getter request,
account/code proof, event publication, source credential or storage migration.

## Source evidence

The official [TON ABI catalog](https://github.com/ton-blockchain/abis) was reviewed.
Public `git -c credential.helper= -c http.extraHeader= -c core.askPass= ls-remote`
resolved `refs/heads/master` to `7dc57067d85c95dc25c09ccaaf108eaba62f6303`.
The metadata, two interfaces and MIT license were fetched as bounded raw files
at that exact revision at `2026-12-05T02:43:45Z`. Exact SHA-256/path metadata is
in [the pin](../../api/upstream/ton-telemint/pin.json); original bytes and license
are retained. No account storage, bidder/message fixtures or upstream binaries
were fetched. This establishes reference provenance, not deployed code identity.
See [ADR 0017](../decisions/0017-ton-abi-reference-and-getter.md).

## Windows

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
go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12
git diff --check
git diff --exit-code -- lochin-project-plan.md ops/postgres
```

All **135 Python contracts**, including real gateway/OpenAPI/HTTP, passed.
The TON verifier checked four source files, two families and three code hashes;
both Telegram pins verified (38/10 symbols). Toncenter package statement
coverage is **91.7%**, not a separate getter-only percentage. Formatting and
actionlint passed. Govulncheck found no known vulnerabilities using database
metadata dated `2026-12-04T21:12:45Z`; this is not an independent security audit.

Tests cover byte/pin/metadata tampering, rehashed getter-layout and error-code
drift, private-slot omission, exact uint120/uint32 bounds, nullable failure
fields, immutable lookup copies, unknown hashes, reference/provenance forgery,
raw deadline sentinels and offline replay. All six fixtures are synthetic.
Decoded unproven input is explicitly unattributed. Deployment verification is
always false and lifecycle outcome unavailable.

```powershell
go test ./libs/toncenter -run '^$' -bench '^BenchmarkDecodeAuctionGetter$' -benchmem -benchtime=200x
go test ./libs/toncenter -run '^$' -fuzz '^FuzzAuctionGetter$' -fuzztime=5s -parallel=2
```

The 200-iteration in-process synthetic benchmark measured **39,940 ns/op,
16,040 B/op, 433 allocs/op**. Catalog first-load cost was not separately isolated.
A bounded two-worker fuzz smoke run passed with **69,672 executions**. Neither
establishes sustained fuzz coverage, provider/TLS/storage latency, production
concurrency or an ingestion SLO.

## Dedicated Linux/Docker verification

Authorized target: `ubuntu@63.185.87.94`, `/home/ubuntu/lochin-testing`, isolated
Compose project `lochin-testing`. Strict known-host/hybrid-only SSH applies.
Source credentials and sessions stayed outside uploads/containers.
The explicitly allow-listed archive contains **230 files**, SHA-256
`e47eec799bc14130a07e236e6b1ce88f47006043569975cee0cdaf5d9788a8fe`.
The [manifest](2026-12-05-ton-abi-getter-manifest.json) hashes the exact bytes
placed in the archive. Its allow-list explicitly includes the four pinned
reference files and original license, and excludes verification logs/history.
The [retained runner](2026-12-05-ton-abi-getter-server.sh) records exact commands.
Verification ran from `2026-12-05T02:55:33Z` to `2026-12-05T02:58:10Z` and exited
**0**. The foreground SSH command also returned 0. Resources observed: Linux
AMD64, 2 CPUs, 7,816 MiB RAM and no swap.

[The retained server log](2026-12-05-ton-abi-getter-server.txt) confirms:

- All 230 source-file hashes, the new TON reference/layout verifier and both
  Telegram pins passed.
- Go 1.26.11 Linux govulncheck v1.10.0 found no known vulnerabilities in its
  `2026-12-04T21:12:45Z` database.
- All **135 Python contracts**, including actual HTTP/OpenAPI, passed. Six CLI
  getter replays reported `source_requests: 0` and false deployment verification.
- Go vet and `go test -race -count=1 ./...` passed in a network-disabled SDK
  container. Docker builds and bundled fixture-based Go checks passed.
- Foundation HTTP probes, rollback-only existing-database checks, fresh-database
  migration replay and deployed synthetic-source contracts passed. No volume
  reset or applied-migration edit was used.
- All eight services were running, with published ports on `127.0.0.1` only.

A separate local `git hash-object` check with/without path filters confirmed
that Git preserves the exact four pinned source-file bytes.

The temporary remote package/manifest/runner copy and extracted public SDK were
removed. The owner-only local key copy, source package and empty temporary
directories were removed; the original external key is unchanged. All **230
packaged files**, including **209 non-doc files**, matched their hashes after
the server run. Final documentation updates followed verification; historical
verification documents/logs are excluded from the tested archive.

## Remaining gates

Anchored account/code and chain proof verification, live getter compatibility,
sanitized live fixtures, full ABI/event decoding, currency/lifecycle evidence,
P2P contracts, metrics/alerts/dashboard, source budgets/comparison and remaining
Spike B/Phase 0 gates are open. No production deployment is claimed.
