# TonAPI full-width NFT getter — 2026-12-05 verification

Scope: Phase 0 Spike B on `codex/gift-membership-getters`, baseline `0dbf2ba`
plus preserved uncommitted work. Original requirements/applied migrations are
unchanged. See [ADR 0023](../decisions/0023-tonapi-public-nft-getter.md) and the
[runbook](../../ops/runbooks/tonapi-nft-getter.md).

## Contract and privacy boundary

Reviewed the [official blockchain method documentation](https://docs.tonapi.io/tonapi/rest-api/blockchain),
[first-party OpenAPI method/TVM stack schema](https://github.com/tonkeeper/opentonapi/blob/master/api/openapi.yml),
[TEP-62](https://github.com/ton-blockchain/TEPs/blob/master/text/0062-nft-standard.md)
and [BOC layout](https://github.com/ton-blockchain/ton/blob/master/crypto/tl/boc.tlb).
The mutable OpenAPI branch was reviewed; no immutable upstream pin is claimed.
The reviewed get-method endpoint provides no requested-height parameter.

A separate Go adapter/CLI makes exactly one fixed-origin `get_nft_data` GET,
with no arguments, redirects or retries. Before credential access it validates
canonical public NFT/parent addresses and an independent exact uint256 index.
It shares the existing bounded MsgAddress BOC decoder, owned TLS 1.3 transport
and provider-bound external credential loader with Toncenter. Existing Toncenter
regressions cover the extracted behavior. No runtime dependency was added.

The five-slot result is validated but only initialized/index/public parent slots
0–2 enter typed output. Owner/content slots 3–4 and free-form decoded enrichment
are never interpreted, hashed or retained in the bundle. Full-width decimal/hex
integers are parsed exactly, TVM booleans must be 0/-1, and malformed bounds,
BOCs, duplicate/case-aliased fields and success/exit contradictions fail closed.
Failed getters retain null facts. Closed bundles require exact derived facts,
UTC timings and normalized digest on offline replay. There is no public route,
event publication, polling, production failover, media request or new storage.

## One additional live request

The public context comes from the earlier
[cross-provider NFT record](../../tests/recorded/ton-nft-comparison/2026-12-05-ChillFlame-337.json),
using its independent Toncenter uint256 index and parent. Exactly one additional
TonAPI GET completed at `2026-12-05T07:49:37.6234883Z`, elapsed **474.31 ms**.
The getter returned exit 0, initialized true, index
`15514274551188286990811809436266046921216055656763923755406317684790849329458`
and the matching parent. The retained result is **matched** with reason
`provider_getter_facts_agree` and mandatory `chain_verified=false`.

The [normalized sample](../../tests/recorded/tonapi-nft-getter/2026-12-05-ChillFlame-337.json)
has snapshot SHA-256
`38b80f1b98093582a8d0b0c561ab0cec7e065f7ce154b1f856fac35d82571d1a`.
It replays with zero source requests. No original response, stack/BOC,
owner/content/enrichment or credentials are saved. The external owner-only
TonAPI file was used only for the authorization header. The earlier indexed NFT
endpoint's negative int64 observation is unchanged and remains unavailable for
exact-index comparison. This establishes a separate getter capability for one NFT.

Execution has no requested/returned common block, code/account/state proof,
finality/freshness guarantee or collection authority. NFT/method identity remains
request context. Older expected facts bind the comparison, not chain truth.
The unsigned digest checks normalized integrity, not source authentication.
One request timing does not establish percentiles, rate ceilings or source budgets.

## Windows verification

Go 1.26.11, Python 3.12.10/OpenSSL 3.0.16, Windows AMD64, Intel Core i5-12400
with 12 logical CPUs. Go vet/unit, all **184 Python contracts**, actual gateway
HTTP/OpenAPI, TON/Telegram reference checks, formatting and whitespace passed.
Govulncheck v1.10.0 found no known Go vulnerabilities using database
`2026-12-04T21:12:45Z`; this is not an independent security audit.

New checks cover seven synthetic variants and the recorded sample; exact uint256
limits/zero/hex, null/failed getters, boolean/stack/success consistency, bounded
hex/base64 parent cells, private-field poisoning, request/header/origin binding,
redirect/429/cancellation/oversize/decode errors, one-call budgets, redacted client
formatting, rehashed fact/privacy/proof tampering and credential-free offline replay.
The Python recorded test also compares full index/parent against the independent
cross-provider fixture without changing the signed indexed value.

TonAPI package coverage is 90.9%; shared sources coverage is 66.4%, with moved
protocol/transport/credential behavior also tested by consumer packages. The new
CLI coverage is 47.0%; no exhaustive CLI filesystem-failure claim is made.
A 200-iteration synthetic decoder benchmark measured **87,766 ns/op, 97,135 B/op,
1,305 allocs/op**. A five-second, two-worker fuzz smoke run passed with **79,892
executions**. Neither measures production concurrency, tail latency or saturation.

## Dedicated Linux/Docker verification

Authorized host `ubuntu@63.185.87.94`, `/home/ubuntu/lochin-testing`, isolated
Compose project `lochin-testing`, strict known-host checking and hybrid-only SSH.
The allow-listed archive contains **338 files**, including **311 outside `docs/`**,
SHA-256 `581c916dc1075a696b6ab80184a3c053a4a7a1a8af6fbe4980c527a893291210`.
See [manifest](2026-12-05-tonapi-nft-getter-manifest.json) and
[runner](2026-12-05-tonapi-nft-getter-server.sh). Both provider key byte strings
were checked absent from Git-listed/unignored files and the packaged source.
Secrets, sessions, virtualenvs, node_modules and historical verification artifacts
were excluded. No source credentials or live provider calls were used on the server.

Verification ran `2026-12-05T07:57:51Z`–`2026-12-05T08:00:56Z`, exit **0**;
the foreground SSH process also returned 0. Linux AMD64 resources: 2 CPUs,
7,816 MiB RAM, no swap. The [server log](2026-12-05-tonapi-nft-getter-server.txt)
has SHA-256 `c17010f6bb44b41800b0ac9ff6231d1355fbf1630490ed706cf1ec4e384ca8bf`
and records:

- All 338 source hashes, TON reference and both Telegram pins passed. Go 1.26.11/
  govulncheck v1.10.0 found no known vulnerabilities using database
  `2026-12-04T21:12:45Z`.
- All **184 Python contracts** passed, including actual gateway HTTP/OpenAPI
  and the recorded full-index cross-check. Seven synthetic bundles plus the
  live normalized sample replayed expected facts with zero source requests.
- Go vet and `go test -race -count=1 ./...` passed in a network-disabled SDK
  container, including the new TonAPI package and CLI. Docker builds and bundled
  fixture-based Go checks passed.
- Foundation HTTP, rollback-only existing-database constraints, fresh-database
  migration replay and deployed synthetic-source checks passed. No data volume
  was reset or applied migration changed.
- All eight services were running, with published ports on `127.0.0.1` only.

All 338 packaged files matched local hashes after the server run. Final
documentation updates followed; all 311 files outside `docs/` were checked again
unchanged. Local documentation links, whitespace and the final repository scan
for both provider keys passed. Temporary remote archive/manifest/runner and SDK
copies were removed. Local temporary SSH key/package files and empty directories
were removed. Original external SSH/provider files remain; no credentials were
uploaded to the test server.

## Remaining gates

Full NFT/event equivalence, authoritative membership and chain proof, representative
sustained endpoint budgets, on-chain gift share, remaining ABI/lifecycle/P2P work,
metrics/alerts/dashboard and production `ChainSource` remain open. This slice does
not complete Spike B or Phase 0; all other original Phase 0 gates still apply.
