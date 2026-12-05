# Bounded Toncenter/TonAPI comparison — 2026-12-05 verification

Scope: Phase 0 Spike B on `codex/gift-membership-getters`, baseline `0dbf2ba`
plus preserved uncommitted work. No public route, event, storage migration,
production failover or production deployment. Requirements/applied migrations
are unchanged. See [ADR 0020](../decisions/0020-bounded-provider-block-comparison.md).

## Credential handling

The user supplied a TonAPI key for development use. It was written through a
filesystem API into a separate file outside the checkout, with exclusive creation
and an owner-only Windows ACL. No key material was put in shell command arguments.
The existing Telegram/Toncenter file was not modified. No source credential,
session or private key was included in an archive or uploaded to the test server.
Key bytes were checked absent from every Git-listed/unignored repository file
before packaging. The development key remains in its protected external file for
the user's later replacement; this is not production KMS custody.

## Source review and live observations

Reviewed [TonAPI authorization](https://docs.tonapi.io/tonapi),
[first-party OpenAPI](https://github.com/tonkeeper/opentonapi/blob/master/api/openapi.yml),
[Toncenter v3 head](https://docs.ton.org/api/v3/blockchain-data/get-masterchain-info)
and [v2 lookup](https://docs.ton.org/api/v2/rpc/lookup-block). OpenAPI was reviewed
on the mutable `master` branch, not pinned as immutable source evidence.

Five total live requests were made across three distinct actions:

1. The first Toncenter v3 head request completed
   `2026-12-05T04:02:06.801700Z`, HTTP 200/432.62 ms. Strict projection rejected
   its hex shard because the initial decoder assumed v2's signed decimal form.
   The [unavailable record](../../tests/recorded/ton-provider-comparison/2026-12-05-masterchain.json)
   was retained with one request, null block and `DECODE_UNAVAILABLE`. Digest:
   `4bab87614b97e544c51b80cf4f1e3246a881fa8734c6e41dc4a36f5b81aa6496`.
2. One explicitly bounded header-format diagnostic read the same public endpoint.
   It emitted only consumed field types, workchain/shard form and hash lengths:
   workchain/sequence integers, hex shard `8000000000000000`, 44-character
   root/file hashes. No original response or timing artifact was persisted.
   The parser correction is operation-specific and has regression tests.
3. A separate corrected capture made three reads, paced 4.2 seconds after each
   prior response. It did not overwrite the unavailable record or automatically
   retry any failed request.

| Corrected capture read | Completion UTC | Elapsed ms | Observation |
|---|---|---|---|
| Toncenter v3 head | 2026-12-05T04:03:09.063079Z | 360.55 | Sequence 109772527 |
| TonAPI head | 2026-12-05T04:03:13.807178Z | 453.20 | Sequence 109772539 |
| TonAPI common-height lookup | 2026-12-05T04:03:18.420041Z | 273.44 | Requested/returned 109772527 |

At common height **109772527**, root hash and file hash exactly agreed. The
[normalized matched record](../../tests/recorded/ton-provider-comparison/2026-12-05-masterchain-aligned.json)
has digest `01671a2c3677f651bf8f75f682803de71f88b95a285500729b16adbb56a0c250`.
It replays with zero source requests and false chain verification. Both TonAPI
requests carried the supplied Bearer header and returned 200. Public endpoints
also allow anonymous calls, so this does not establish account tier/token scope.

Head reads were about 4.74 seconds apart. The +12 sequence difference cannot
establish indexing lag, freshness, winner/ranking or relative provider quality.
Each elapsed value is one fresh TLS connection/request/decode observation, not a
percentile, throughput estimate, safe rate ceiling or SLO. No 429 occurred in the
corrected sample; rate-tier limits were not probed. The other provider-alignment
direction has synthetic coverage only.

All records exclude original bodies, account/creator/owner/bidder data, balance,
code/BOC, Telegram personal fields and keys. Only closed public block coordinates,
operation/requested height, timings, HTTP status and fixed error codes remain.
Unsigned normalized digests detect changes but do not authenticate providers or
prove consensus/finality. NFT/event/currency equivalence was not tested.

## Windows verification

Go 1.26.11; Python 3.12.10 with OpenSSL 3.0.16; Windows AMD64, Intel Core
i5-12400, 12 logical CPUs. No production Go or Python dependency changed.

```powershell
go vet ./...
go test -count=1 -cover ./...
.\.venv\Scripts\python.exe -m unittest discover -s tests/contract -q
.\.venv\Scripts\python.exe ops/verify_ton_abi.py
.\.venv\Scripts\python.exe ops/telegram_schema_watch.py verify
.\.venv\Scripts\python.exe ops/telegram_schema_watch.py verify --watchlist api/upstream/telegram-auction-watchlist.json --pin api/upstream/telegram-auction-schema-pin.json
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 -version
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
.\.venv\Scripts\python.exe ops/compare_ton_providers.py --replay tests/recorded/ton-provider-comparison/2026-12-05-masterchain-aligned.json
git diff --check
git diff --exit-code -- lochin-project-plan.md ops/postgres
```

Go vet/unit and all **160 Python contracts**, including real HTTP/OpenAPI,
passed. TON/Telegram pins, formatting and whitespace passed. Govulncheck v1.10.0
found no known vulnerabilities using database `2026-12-04T21:12:45Z`; this is not
an independent audit. Go source and its coverage are unchanged in this slice.

Eleven new contracts cover seven synthetic states, both recorded runs, operation-
specific shard formats, exact common-height selection, block disagreement, source
field poisoning, TLS/host/header isolation, request bodies, redirects/429/transport/
malformed/oversized errors, no retries, early stop/pacing, external/provider-bound
credentials, integer/clock/order/digest/rehashed semantic tampering, false proof,
offline replay and output collision rejection before credentials.

## Dedicated Linux/Docker verification

Authorized host `ubuntu@63.185.87.94`, `/home/ubuntu/lochin-testing`, isolated
Compose project `lochin-testing`. Strict known-host checking and hybrid-only SSH
apply. The explicit allow-list package contains **286 files**, **262 non-doc
files**, SHA-256 `deee481d852205f86e61409aa3aee27242b2e02a833ab7a6add27067f57844fc`.
See [manifest](2026-12-05-ton-provider-comparison-manifest.json) and
[runner](2026-12-05-ton-provider-comparison-server.sh). Secret files, node_modules,
virtualenvs and historical verification artifacts are excluded. The server uses
only offline saved replays, with no source credentials or provider calls.

Remote verification ran from `2026-12-05T04:07:48Z` to
`2026-12-05T04:10:39Z` and exited **0**. Linux AMD64 resources: 2 CPUs,
7,816 MiB RAM, no swap. The [retained log](2026-12-05-ton-provider-comparison-server.txt)
has SHA-256 `4e1f77ff8151d6e7641fcf1938297411de633303f00f26f1f97326168c5aa6d4`
and confirms:

- All 286 exact source-file hashes, the TON reference verifier and both Telegram
  pins passed. Go 1.26.11/govulncheck v1.10.0 found no known vulnerabilities using
  database `2026-12-04T21:12:45Z`.
- All **160 Python contracts**, including actual HTTP/OpenAPI and recorded
  samples, passed. All nine comparison CLI replays returned the expected status,
  count and exit code, with zero source requests and false chain verification.
- Go vet and `go test -race -count=1 ./...` passed in a network-disabled SDK
  container. Docker builds and bundled fixture-based Go checks passed.
- Foundation HTTP probes, rollback-only existing-database constraints,
  fresh-database migration replay and deployed synthetic-source checks passed.
  No volume was reset or applied migration modified.
- All eight services were running with published ports on `127.0.0.1` only.

All 286 packaged files matched local hashes after the server run. Final docs
updates followed; all 262 non-doc packaged files were checked again unchanged.
Local documentation links/whitespace and a final repository scan for both provider
keys passed. The remote temporary package/manifest/runner and extracted SDK were
removed. Local temporary SSH key/package copies and empty directories were
removed; original external SSH and provider credential files remain. The TonAPI
file's owner-only ACL was rechecked after cleanup.

## Remaining Phase 0 gates

Representative sustained provider/session budgets, meaningful latency/availability
comparisons, NFT/event equivalence and source coverage/on-chain share remain open.
Successful live auction numeric state, full ABI/lifecycle/P2P decoding, chain proofs,
production `ChainSource`, metrics/alerts/dashboard, search/media/compliance and
competitive spikes remain open. No Phase 0 exit or production SLO is claimed.
