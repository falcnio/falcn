# Cross-provider NFT facts — 2026-12-05 verification

Scope: Phase 0 Spike B on `codex/gift-membership-getters`, baseline `0dbf2ba`
plus preserved uncommitted work. Requirements/applied migrations are unchanged.
No public route, event publication, owner/profile link, coverage denominator,
production failover or deployment. See [ADR 0022](../decisions/0022-cross-provider-nft-facts.md).

## Source contract review

Reviewed [TonAPI NFT documentation](https://docs.tonapi.io/tonapi/rest-api/nft)
and its [first-party OpenAPI](https://github.com/tonkeeper/opentonapi/blob/master/api/openapi.yml),
especially `GET /v2/nfts/{account_id}`, `NftItem.index` (int64), the reported
collection flag and optional code/data hashes. The mutable branch was reviewed;
no immutable upstream pin is claimed. Toncenter's previously validated exact-item
projection/request shape was reread. No unrelated API, wallet history or media
endpoint was queried.

The normalized boundary distinguishes exact uint256 Toncenter strings from
TonAPI signed int64 JSON integers. Python's exact integer parser is used, never
a floating-point conversion. Negative/wide values are preserved as source-index
strings with explicit domains and unavailable cross-domain comparison. No low-bit
conversion, signed reinterpretation or mapping to a gift serial is attempted.

The transport was extracted into a shared fixed-origin projection function,
preserving the existing head/block behavior and key/header isolation. NFT parsing
reuses the existing CRC16/mainnet address normalizer without constructing a
Telegram client. Owners, original personal/bidder fields, metadata, sale/beneficiary,
DNS/profile, previews and media URLs are dropped before normalized serialization.

## One bounded live gift sample

The requested public NFT came from the existing validated
[ChillFlame discovery record](../../tests/recorded/gift-discovery/2026-12-03-ChillFlame-337.json).
Exactly two fixed-origin reads were made, with a 4.2-second wait between them:

| Endpoint | Completion UTC | Elapsed ms |
|---|---|---:|
| Toncenter v3 exact NFT item, limit 1/offset 0 | 2026-12-05T05:47:56.123843Z | 430.70 |
| TonAPI exact NFT item | 2026-12-05T05:48:00.776582Z | 306.44 |

Both returned valid HTTP 200 facts. NFT address, reported parent collection,
code hash and data hash agree. Toncenter reported uint256 index
`15514274551188286990811809436266046921216055656763923755406317684790849329458`;
TonAPI reported int64 `-3824455680331982542`. No claim about the implementation
cause is made. The saved result is **partial**, index agreement **unavailable**.
TonAPI's `verified=true` is only a retained source flag; `chain_verified=false`.

[The normalized sample](../../tests/recorded/ton-nft-comparison/2026-12-05-ChillFlame-337.json)
has snapshot SHA-256
`4d502cdc2ccb14c966104de213fa2b707e05e4c57afa4e317046f6f0ee8d4a4a`.
It replays with zero source requests. No original body, ownership/bidder/sale,
metadata/media or credentials are saved. Separate owner-only provider files stayed
outside source, arguments, reports, archives and containers.

These current-index responses have different observation times and no shared
requested block. Agreement does not establish chain proof, authoritative collection
membership, deployed code, current ownership, finality, freshness, completeness,
canonical index equivalence or lifecycle outcome. A data-hash disagreement could
also reflect changed state; the tool never chooses a winner or publishes an event.
The unsigned digest checks normalized integrity, not provider authenticity.
The two timings are single fresh-connection observations, not latency percentiles,
rate ceilings, source-budget conclusions or production SLOs.

## Windows verification

Go 1.26.11; Python 3.12.10/OpenSSL 3.0.16; Windows AMD64, Intel Core i5-12400,
12 logical CPUs. No runtime dependency or CI workflow changed.

```powershell
go vet ./...
go test -count=1 -cover ./...
.\.venv\Scripts\python.exe -m unittest discover -s tests/contract -q
.\.venv\Scripts\python.exe ops/verify_ton_abi.py
.\.venv\Scripts\python.exe ops/telegram_schema_watch.py verify
.\.venv\Scripts\python.exe ops/telegram_schema_watch.py verify --watchlist api/upstream/telegram-auction-watchlist.json --pin api/upstream/telegram-auction-schema-pin.json
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 -version
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
.\.venv\Scripts\python.exe ops/compare_ton_nft.py --replay tests/recorded/ton-nft-comparison/2026-12-05-ChillFlame-337.json
git diff --check
git diff --exit-code -- lochin-project-plan.md ops/postgres
```

Go vet/unit and all **179 Python contracts**, including actual gateway/HTTP/
OpenAPI and shared transport regressions, passed. TON/Telegram pins, formatting
and whitespace checks passed. Govulncheck v1.10.0 found no known Go vulnerabilities
using database `2026-12-04T21:12:45Z`; this is not an independent security audit.
Go source/coverage are unchanged in this slice.

Ten new contracts cover nine synthetic variants, the recorded signed-index case,
exact uint256/int64 limits/zero/negative/large integers, missing nullable facts,
request/nested-parent binding, duplicate/case/shape rejection, private-field/media
poisoning, exact hosts/headers/query/path, redirects/404/429/malformed/oversized
errors, no retries/media reads, one/two-call stop budgets, rehashed privacy/domain/
clock/pacing/summary/proof tampering, offline replay and output rejection before
credential reads. Existing head/block/series tests passed against the shared transport.

## Dedicated Linux/Docker verification

Authorized host `ubuntu@63.185.87.94`, `/home/ubuntu/lochin-testing`, isolated
Compose project `lochin-testing`. Strict known-host checking/hybrid-only SSH.
The allow-listed source archive contains **316 files**, **290 non-doc files**,
SHA-256 `3b43e9245346fa430c62643b48dd818a00e5db9180a2d5176513b5b2b0cef0a8`.
See [manifest](2026-12-05-ton-nft-comparison-manifest.json) and
[runner](2026-12-05-ton-nft-comparison-server.sh). Provider key bytes were checked
absent from every Git-listed/unignored repository file before packaging. Secrets,
sessions, virtualenvs, node_modules and historical verification artifacts are
excluded. Only saved offline replays run on the server; no source credentials or
live provider calls are used there.

Remote verification ran from `2026-12-05T05:52:48Z` to
`2026-12-05T05:55:24Z` and exited **0**. The foreground SSH process returned 0
too. Linux AMD64 resources: 2 CPUs, 7,816 MiB RAM, no swap. The
[retained server log](2026-12-05-ton-nft-comparison-server.txt) has SHA-256
`f636c2cdacdba1212540364265b4bb42a1d81ff2f79eb907e069ac0768576828`
and confirms:

- All 316 exact source-file hashes, the TON reference verifier and both Telegram
  pins passed. Go 1.26.11/govulncheck v1.10.0 found no known vulnerabilities using
  database `2026-12-04T21:12:45Z`.
- All **179 Python contracts**, including actual HTTP/OpenAPI, transport regression
  and recorded facts, passed. Nine synthetic CLI replays plus the live normalized
  sample returned expected facts/counts/exit codes and zero source requests.
- Go vet and `go test -race -count=1 ./...` passed in a network-disabled SDK
  container. Docker builds and bundled fixture-based Go checks passed.
- Foundation HTTP probes, rollback-only existing-database constraints,
  fresh-database migration replay and deployed synthetic-source checks passed.
  No data volume was reset or applied migration modified.
- All eight services were running with published ports on `127.0.0.1` only.

All 316 packaged files matched local hashes after the server run. Final docs
updates followed; all 290 non-doc packaged files were checked again unchanged.
Local documentation links, whitespace and the final repository scan for both
provider keys passed. Temporary remote archive/manifest/runner and SDK copies were
removed. Local temporary SSH key/package copies and empty directories were removed;
original external SSH/provider files remain. No source credentials were uploaded.

## Remaining gates

Full NFT/event equivalence, exact-index availability across providers, authoritative
collection membership/chain proof, representative sustained endpoint budgets,
on-chain gift share, complete ABI/lifecycle/P2P decoding, metrics/alerts/dashboard
and production `ChainSource` remain open. No provider selection, Spike B completion
or Phase 0 exit is claimed. Other Phase 0 benchmark/media/compliance/competitive
work remains required by the original plan.
