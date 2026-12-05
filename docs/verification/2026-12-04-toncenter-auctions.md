# Indexed Getgems auction facts — 2026-12-04 verification

Scope: Phase 0 Spike B source contracts, branch `codex/gift-membership-getters`,
baseline `0dbf2ba` plus preserved uncommitted work. No live auction capture,
source credential, bidder identity, canonical event, public route, original-plan
change or applied-migration edit is part of this slice.

## Source review and limits

Read the [official TON endpoint documentation](https://docs.ton.org/api/v3/nfts/get-nft-sales-and-auctions)
and [Nodit's compatible-provider reference](https://developer.nodit.io/en/chains/ton/api-v3/nftsales/)
on 2026-12-04. The former establishes the shared request; its visible example
contains fixed-price details. The auction candidate shape comes from the latter.
GitHub Getgems/TON ABI tree retrieval was unavailable. No pinned upstream schema,
approved ABI/code hash, live Toncenter compatibility or verified currency scale
is claimed. See [ADR 0015](../decisions/0015-indexed-auction-facts.md).

## Windows checks

Environment: Go 1.26.11, windows/amd64, Intel Core i5-12400, 12 logical CPUs.
Passed:

```powershell
go vet ./...
go test -count=1 -cover ./...
.\.venv\Scripts\python.exe -m unittest discover -s tests/contract -q
.\.venv\Scripts\python.exe ops/telegram_schema_watch.py verify
.\.venv\Scripts\python.exe ops/telegram_schema_watch.py verify --watchlist api/upstream/telegram-auction-watchlist.json --pin api/upstream/telegram-auction-schema-pin.json
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 -version
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
git diff --check
git diff --exit-code -- lochin-project-plan.md ops/postgres
```

All **122 Python contracts**, including temporary real gateway/OpenAPI/HTTP,
passed. Whole-package Toncenter statement coverage: **91.3%**, not a separately
measured auction-only percentage. Both Telegram pins verified offline (38/10
symbols). Go formatting passed. Govulncheck found no known vulnerabilities with
database metadata `2026-11-24T15:56:00Z`; this is not an independent audit.

Tests cover six synthetic states, exact 38-digit bid values and uint64 LT,
bidder/owner/fee-recipient omission, required nullable fields, duplicate/case
aliases, wrong binding/kind, bounded HTTP/decode failures, no retries, cancelled
body reads, offline CLI replay, future observation facts and rehashed semantic
tampering. End/cancel flags and deadlines remain independent provider facts;
no winners, bid counts, settlements, finality or freshness are inferred.

```powershell
go test ./libs/toncenter -run '^$' -bench '^BenchmarkDecodeIndexedAuction$' -benchmem -benchtime=200x
go test ./libs/toncenter -run '^$' -fuzz '^FuzzIndexedAuctionSource$' -fuzztime=5s -parallel=2
```

The 200-iteration synthetic in-process benchmark measured **124,134 ns/op,
44,079 B/op and 1,184 allocs/op**. A two-worker bounded fuzz smoke run passed
with **60,787 executions**. These do not measure provider/TLS/storage latency,
production concurrency, sustained fuzz coverage or an ingestion SLO.

## Dedicated Linux/Docker verification

Authorized target: `ubuntu@63.185.87.94`, `/home/ubuntu/lochin-testing`, isolated
Compose project `lochin-testing`. Strict known-host verification and hybrid-only
SSH options apply. Credentials/sessions are excluded from source archives and
containers. The explicitly allow-listed archive contains **194 files**, with
SHA-256 `f42d2b5009cf6a57e6da38465d4ec7ccddea73e084738629d08a0ee5d5392521`.
The [manifest](2026-12-04-toncenter-auctions-manifest.json) was generated from
the same bytes placed in the archive; every path/hash is checked on the server.
The [retained runner](2026-12-04-toncenter-auctions-server.sh) records exact
commands. Verification ran from `2026-12-04T13:32:21Z` to
`2026-12-04T13:35:06Z` and exited **0**. The foreground SSH command also returned
0. Resources observed: Linux AMD64, 2 CPUs, 7,816 MiB RAM and no swap.

[The retained server log](2026-12-04-toncenter-auctions-server.txt) confirms:

- All 194 manifest hashes and both offline Telegram pins passed.
- Go 1.26.11 Linux govulncheck v1.10.0 found no known vulnerabilities in its
  database dated `2026-11-24T15:56:00Z`.
- All **122 Python contracts**, including actual HTTP/OpenAPI, passed. Six CLI
  fixture replays reported `source_requests: 0`.
- Go vet and `go test -race -count=1 ./...` passed in a network-disabled SDK
  container. Docker builds and bundled fixture-based Go tests passed.
- Foundation HTTP probes, rollback-only existing-database checks, fresh-database
  migration replay and deployed synthetic-source contracts passed. No volume
  reset or applied-migration edit was used.
- All eight services were running, with published ports on `127.0.0.1` only.

The remote archive/manifest/runner copy and extracted public SDK were removed.
The owner-only local key copy, local package and empty temporary directories
were also removed; the original external key is unchanged. All **194 packaged
files**, including **175 non-doc source files**, still matched their hashes
after the server run. Final progress-log updates followed verification; verification
documents/logs are excluded from the tested archive.

## Remaining gates

Live sanitized auction fixtures, provider-schema pinning, currency units,
approved code hashes/ABIs, lifecycle and pending/final event evidence, daemon
metrics/alerts/dashboard, provider comparison/budgets, telemint/P2P, general slug
mapping and measured on-chain share remain open. Phase 0 is not complete and
no external integration or production deployment is claimed.
