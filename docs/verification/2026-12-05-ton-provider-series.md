# Alternating provider head baseline — 2026-12-05 verification

Scope: Phase 0 Spike B on `codex/gift-membership-getters`, baseline `0dbf2ba`
plus preserved uncommitted work. Requirements/applied migrations are unchanged.
No public route, canonical event, production scheduler/failover or deployment.
See [ADR 0021](../decisions/0021-bounded-provider-head-series.md).

## Live sampling method and observations

The [TonAPI authentication/rate documentation](https://docs.tonapi.io/tonapi)
was reviewed before capture. Existing owner-only external provider files were
reused; no key material appeared in command arguments, output, source archives
or containers. The fixed provider transport/projector from the prior comparison
was reused. No account, NFT, transfer, getter, owner or bidder data was requested.

The opt-in series planned **12 rounds**, maximum **24 requests**, alternating
Toncenter/TonAPI then TonAPI/Toncenter. Every request was sequential with a fresh
verified TLS 1.3 connection, 15-second socket timeout, 1 MiB response ceiling and
4.2-second wait after the prior response, including round boundaries. First source
error/429 would stop capture. No retry, redirect, concurrency or rate increase.

The run completed from `2026-12-05T05:30:31.422339Z` to
`2026-12-05T05:32:18.036200Z`: **106,613.86 ms**, **24 valid HTTP 200 responses**,
**12 successful samples per method**, no observed source errors, 429s or head
regressions. Each provider was queried first in six rounds.

| Head method | n | Min ms | p50 ms | p95 ms | p99 ms | Max ms |
|---|---:|---:|---:|---:|---:|---:|
| Toncenter `/api/v3/masterchainInfo` | 12 | 323.64 | 354.29 | 415.88 | 415.88 | 415.88 |
| TonAPI `/v2/blockchain/masterchain-head` | 12 | 271.96 | 297.84 | 335.51 | 335.51 | 335.51 |

Quantiles use nearest rank over successful calls only. With n=12, p95/p99 equal
the sample maximum. Times include fresh connection/TLS/request/body read/decode
cost. Context construction and pacing are outside individual call timers and are
included in the overall window. No confidence bounds, production tails, safe
ceiling, sustained availability or primary-provider ranking are established.
This is one short sequential workstation sample for head endpoints; representative
NFT/transfer/getter methods and longer observations remain unmeasured.

Toncenter first/last observed sequences were 109785461/109785726; TonAPI's were
109785474/109785714. Different observations have different times/order, so neither
sequence differences nor head progression establish indexing lag/freshness or
consensus. No root-hash comparison across different heights was performed.
Public endpoint 200s also do not establish a credential's account tier/scope.

[The normalized record](../../tests/recorded/ton-provider-series/2026-12-05-head-baseline.json)
has SHA-256 `6c07c7e24036a30cbb4c595dddeaececc4e8e9a216afd6fce6e26986384c5f15`.
It retains only public block facts, fixed call metadata, the sampling window and
derived summaries. No raw responses, creator/owner/bidder/account fields, balances,
BOC, Telegram original personal fields or keys remain. The digest is unsigned;
`chain_verified=false` is mandatory. Replay checks integrity/relationships and
uses zero source requests. Wall-clock/pacing metadata is not a clock proof.

## Windows verification

Go 1.26.11, Windows AMD64 workstation, Intel Core i5-12400/12 logical CPUs;
Python 3.12.10/OpenSSL 3.0.16. No runtime dependency or CI workflow was changed.

```powershell
go vet ./...
go test -count=1 -cover ./...
.\.venv\Scripts\python.exe -m unittest discover -s tests/contract -q
.\.venv\Scripts\python.exe ops/verify_ton_abi.py
.\.venv\Scripts\python.exe ops/telegram_schema_watch.py verify
.\.venv\Scripts\python.exe ops/telegram_schema_watch.py verify --watchlist api/upstream/telegram-auction-watchlist.json --pin api/upstream/telegram-auction-schema-pin.json
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 -version
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
.\.venv\Scripts\python.exe ops/measure_ton_providers.py --replay tests/recorded/ton-provider-series/2026-12-05-head-baseline.json
git diff --check
git diff --exit-code -- lochin-project-plan.md ops/postgres
```

Go vet/unit and all **169 Python contracts**, including actual gateway/HTTP/
OpenAPI, passed. TON/Telegram pins, formatting and whitespace passed. Govulncheck
v1.10.0 found no known Go vulnerabilities using database `2026-12-04T21:12:45Z`;
this is not an independent security audit. Go source/coverage are unchanged.

Nine new contracts cover five synthetic states, the recorded sample, alternating
order, exact request budget, first-error stop/global pacing, success-only nearest-
rank/null statistics, head regressions, source call-schema drift, invalid budgets
before network, private fields, requested-height injection, rehashed clock/pacing/
window/order/summary/digest/proof tampering, credential-free replay and output
collision checks. Missing successful data is null rather than a fabricated zero.

## Dedicated Linux/Docker verification

Authorized host `ubuntu@63.185.87.94`, `/home/ubuntu/lochin-testing`, isolated
Compose project `lochin-testing`. Strict known-host checking and hybrid-only SSH.
The explicit allow-list archive contains **299 files**, **274 non-doc files**,
SHA-256 `913ace7fd0b4f66a109456d4232a9110381bf89f091987628f8ecf8c837be415`.
See [source manifest](2026-12-05-ton-provider-series-manifest.json) and
[runner](2026-12-05-ton-provider-series-server.sh). Provider key bytes were checked
absent from every Git-listed/unignored repository file before packaging. Secrets,
virtualenvs, node_modules and historical verification artifacts are excluded.
The server uses only offline saved replays, with no provider calls or credentials.

Remote verification ran from `2026-12-05T05:34:59Z` to
`2026-12-05T05:37:27Z` and exited **0**; the foreground SSH process also returned
0. Linux AMD64 resources: 2 CPUs, 7,816 MiB RAM, no swap. The
[retained log](2026-12-05-ton-provider-series-server.txt) has SHA-256
`0e8c2456a52180788e3d7b699aedb46641151ff316f43112525851a6ada41236`
and confirms:

- All 299 exact source-file hashes, the TON reference verifier and both Telegram
  pins passed. Go 1.26.11/govulncheck v1.10.0 found no known vulnerabilities using
  database `2026-12-04T21:12:45Z`.
- All **169 Python contracts**, including real HTTP/OpenAPI and recorded-series
  checks, passed. Five synthetic CLI replays plus the recorded baseline returned
  expected statuses/counts/exit codes, zero source requests and false chain proof.
- Go vet and `go test -race -count=1 ./...` passed in a network-disabled SDK
  container. Docker builds and bundled fixture-based Go checks passed.
- Foundation HTTP probes, rollback-only existing-database constraints,
  fresh-database migration replay and deployed synthetic-source checks passed.
  No volume was reset or applied migration modified.
- All eight services were running with published ports on `127.0.0.1` only.

All 299 packaged files matched local hashes after the server run. Final docs
updates followed; all 274 non-doc packaged files were checked again unchanged.
Local links/whitespace and the final repository scan for both provider keys passed.
Temporary remote archive/manifest/runner and SDK copies were removed. Local
temporary SSH key/package copies and empty directories were removed. Original
external SSH/provider files remain; no source credentials were uploaded.

## Remaining gates

Representative sustained source budgets/limits, longer latency/availability
measurements, NFT/event equivalence, on-chain gift share, successful live auction
numeric state, full ABI/lifecycle/P2P decoding and chain proof remain open. No
production `ChainSource`, metrics/alerts/dashboard, primary/fallback decision,
Spike B completion or Phase 0 exit is claimed. Search, media, compliance and
competitive measurements still follow the Phase 0 plan.

## Addendum 2026-12-11 — 60-round sustained baseline

Bounds raised deliberately (tool + schema caps: 60 rounds / 120 requests /
1,800 s window; default remains 12 rounds). One completed run from the
workstation (paced client only; provider keys stayed in the external
workstation files and were never synced to the server, per owner policy):

- Window `2026-12-11T19:06:20.530793Z` → `19:15:38.899419Z` (558.37 s),
  **120/120 HTTP 200, 60 successes per provider, 0 errors, 0 rate limits,
  0 head regressions**; each provider first in 30 rounds.
- Toncenter `/api/v3/masterchainInfo` (n=60): min 319.75 ms, p50 364.56,
  p95 402.34, p99/max 468.69.
- TonAPI `/v2/blockchain/masterchain-head` (n=60): min 312.40 ms,
  p50 333.21, p95 365.73, p99/max 406.95.
- Nearest-rank percentiles over successful calls. With n=60 the p95 is a
  real interior order statistic (57th of 60), unlike the n=12 baseline
  where p95=p99=max. This strengthens — but does not close — sustained
  budget evidence: still one workstation network path, head endpoints
  only, no safe-ceiling or primary-provider claim (the two providers'
  samples interleave in time; the ~30 ms p50 gap is within-path noise
  territory, not a ranking decision).

Record: `tests/recorded/ton-provider-series/2026-12-11-provider-series-60.json`,
SHA-256 `6397e53a067908c232742a2ea1160a5e78d927ba468ec35762dc0500af8eacf2`;
replay-validates offline (Go-side facts unchanged; the 12-round recorded
bundle still validates under the raised caps). A first 60-round attempt
completed all 120 requests but was discarded by the pre-raise facts
schema caps (a harness bug, fixed before this run); no partial numbers
from that attempt are claimed.
