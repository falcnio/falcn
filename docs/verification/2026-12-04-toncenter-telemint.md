# Indexed telemint asset facts — 2026-12-04 verification

Scope: Phase 0 Spike B, branch `codex/gift-membership-getters`, baseline
`0dbf2ba` plus preserved uncommitted source/privacy work. No live telemint capture,
bidder identity, source credential, event write, public route, applied-migration
edit or original-plan change is part of this slice.

## Source review and limits

Read [official TON indexed endpoint documentation](https://docs.ton.org/api/v3/nfts/get-nft-sales-and-auctions),
[Nodit's compatible-provider reference](https://developer.nodit.io/en/chains/ton/api-v3/nftsales/),
and the first-party [telemint README](https://github.com/TelegramMessenger/telemint)
and [TL-B description](https://github.com/TelegramMessenger/telemint/blob/main/telemint.tlb)
on 2026-12-04. The provider candidate shape is not live Toncenter compatibility.
TL-B/README access establishes protocol context, not a deployed code hash or
approved ABI. The public GitHub API revision lookup returned HTTPError;
no immutable revision or raw-source digest is claimed. No implementation source
was copied. See [ADR 0016](../decisions/0016-indexed-telemint-facts.md).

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

All **128 Python contracts**, including actual temporary gateway/OpenAPI/HTTP,
passed. Whole Toncenter package statement coverage is **91.8%**, not a separate
telemint-only percentage. Both offline Telegram pins verified (38/10 symbols).
Formatting passed. Govulncheck found no known vulnerabilities with database
metadata `2026-11-24T15:56:00Z`; this is not an independent audit.

Tests cover canonical username/+888 matches, numeric-username ambiguity, separate
contract/NFT/name/type mismatches, null/zero/empty facts, exact bid/uint64 LT/
string-valued bid timestamps, strict schemas/JSON, private-field omission,
bounded reads/no retries, safe failures, cancelled body reads, credential-free
CLI replay and rehashed name/binding/time/fact tampering. No ownership,
assignment, winner, bid count, settlement, finality or freshness is inferred.

```powershell
go test ./libs/toncenter -run '^$' -bench '^BenchmarkDecodeIndexedTelemint$' -benchmem -benchtime=200x
go test ./libs/toncenter -run '^$' -fuzz '^FuzzIndexedTelemintSource$' -fuzztime=5s -parallel=2
```

The 200-iteration in-process synthetic benchmark measured **115,480 ns/op,
42,727 B/op and 1,143 allocs/op**. A two-worker bounded fuzz smoke run passed
with **600 executions**; this is limited smoke evidence, not sustained fuzz
coverage. Neither check measures provider/TLS/storage latency, production
concurrency or an ingestion SLO.

## Dedicated Linux/Docker verification

Authorized target: `ubuntu@63.185.87.94`, `/home/ubuntu/lochin-testing`, isolated
Compose project `lochin-testing`. Strict known-host verification and hybrid-only
SSH options apply. Credentials/sessions are excluded from uploads/containers.
The explicitly allow-listed archive contains **208 files**, with SHA-256
`d7d2bd54768ede3e51cf3bc3561696980dd9d9ea07b6549ebc8388b0d09d10a0`.
The [manifest](2026-12-04-toncenter-telemint-manifest.json) hashes the exact bytes
placed in the archive; paths/hashes are checked on the server. The
[retained runner](2026-12-04-toncenter-telemint-server.sh) records exact commands.
Verification ran from `2026-12-04T13:51:29Z` to `2026-12-04T13:54:17Z` and exited
**0**. The foreground SSH command also returned 0. Resources observed: Linux
AMD64, 2 CPUs, 7,816 MiB RAM, no swap.

[The retained server log](2026-12-04-toncenter-telemint-server.txt) confirms:

- All 208 manifest hashes and both offline Telegram protocol pins passed.
- Go 1.26.11 Linux govulncheck v1.10.0 found no known vulnerabilities in its
  database dated `2026-11-24T15:56:00Z`.
- All **128 Python contracts**, including actual HTTP/OpenAPI, passed. Six CLI
  fixture replays reported `source_requests: 0`.
- Go vet and `go test -race -count=1 ./...` passed in a network-disabled SDK
  container. Docker builds and bundled fixture-based Go tests passed.
- Foundation HTTP probes, rollback-only existing-database integrity checks,
  fresh-database migration replay and deployed synthetic-source contracts passed.
  No volume reset or applied-migration edit was used.
- All eight services were running, with published ports on `127.0.0.1` only.

The remote source package/manifest/runner copy and extracted public SDK were
removed. The temporary owner-only local key copy, package and empty directories
were also removed; the original external key is unchanged. All **208 packaged
files**, including **188 non-doc source files**, still matched their hashes after
the server run. Final documentation updates followed verification; verification
documents/logs are excluded from the tested archive.

## Remaining gates

Live sanitized fixtures, pinned provider schema, approved deployed ABIs/code
hashes, collection authority, currency units, lifecycle and pending/final event
evidence, daemon metrics/alerts/dashboard, provider budgets/comparison, P2P,
general slug mapping and measured on-chain share remain open. Phase 0 is not
complete; no production deployment or external integration is claimed.
