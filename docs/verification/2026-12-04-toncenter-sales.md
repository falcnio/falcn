# Indexed fixed-price source-contract verification — 2026-12-04

Scope: Phase 0 Spike B source facts, on branch `codex/gift-membership-getters`,
baseline `0dbf2ba` plus preserved uncommitted source/privacy/crypto work. No live
sale capture, source credentials, public route, event publication, applied
migration or original-plan change belongs to this slice.

## Source review

Read the [official TON v3 endpoint documentation](https://docs.ton.org/api/v3/nfts/get-nft-sales-and-auctions)
and [Nodit's compatible-provider documentation](https://developer.nodit.io/en/chains/ton/api-v3/nftsales/)
on 2026-12-04. The former describes the exact contract-address lookup and shows
the selected response fields. The latter documents the provider kind and the
ambiguous completion outcome. Its unit description does not establish a verified
Toncenter ABI/currency scale. No upstream machine-readable schema was pinned;
attempted official Toncenter schema/repository retrieval was unavailable.
See [ADR 0014](../decisions/0014-indexed-sale-facts.md).

## Windows

Go 1.26.11, windows/amd64; Intel Core i5-12400, 12 logical CPUs. Passed:

```powershell
go vet ./...
go test -count=1 -cover ./...
.\.venv\Scripts\python.exe -m unittest discover -s tests/contract -v
.\.venv\Scripts\python.exe ops/telegram_schema_watch.py verify
.\.venv\Scripts\python.exe ops/telegram_schema_watch.py verify --watchlist api/upstream/telegram-auction-watchlist.json --pin api/upstream/telegram-auction-schema-pin.json
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 -version
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
git diff --check
git diff --exit-code -- lochin-project-plan.md ops/postgres
```

All **116 Python contracts** passed, including the real temporary gateway and
OpenAPI/HTTP tests. Toncenter library statement coverage: **90.7%** (the whole
package, not a separate sale-decoder percentage). Both Telegram pins verified
offline: 38 and 10 symbols. Formatting checks passed for the changed Go packages.
`govulncheck` found no known vulnerabilities; recorded database update time was
`2026-11-24T15:56:00Z`. That database result is not an independent security audit.

Four synthetic variants replay without constructing a client or reading
credentials. Fake transports test exactly one bound request, no retries or
redirects, safe HTTP/decode failures, cancellation before requests and unavailable
empty results. Strict contracts reject identities, extra/case-aliased fields,
lossy money/LT representations, recomputed-hash binding/future-time tampering
and unsupported sold/finality claims. No real upstream sale request was made.

```powershell
go test ./libs/toncenter -run '^$' -bench '^BenchmarkDecodeIndexedSale$' -benchmem -benchtime=200x
go test ./libs/toncenter -run '^$' -fuzz '^FuzzIndexedSaleBundleJSON$' -fuzztime=5s -parallel=2
```

The small in-process synthetic decoder benchmark measured **78,502 ns/op,
33,944 B/op, 874 allocs/op** over 200 iterations. This includes JSON projection
and validation, not TLS, provider latency, storage or production concurrency.
The bounded fuzz smoke run passed but completed only **4 executions** with two
workers; it provides no substantial fuzz-coverage evidence.

## Dedicated Linux/Docker test

Target: authorized `ubuntu@63.185.87.94`, `/home/ubuntu/lochin-testing`, isolated
Compose project `lochin-testing`. Strict known-host verification and hybrid-only
KEX options were used with Git OpenSSH; no SSH daemon or global client settings
were changed. Credentials/sessions were excluded from uploads and containers.

The explicitly allow-listed archive contains **180 files**. Its SHA-256 is
`76f87d1eae5f094998611157b31ac2c8108bf80f2ce7e653f8cb61c9f4daabf2`.
Each file was hashed from the same bytes placed in the archive and checked
against the manifest on the server. Historical verification logs were excluded.

[The retained runner](2026-12-04-toncenter-sales-server.sh) records the exact
Linux commands; [the manifest](2026-12-04-toncenter-sales-manifest.json) records
the packaged file hashes. Verification ran from `2026-12-04T13:14:09Z` to
`2026-12-04T13:16:59Z`, exiting **0**. The foreground SSH command also returned 0.
Resources observed: Linux AMD64, 2 CPUs, 7,816 MiB RAM, no swap.

[The retained server output](2026-12-04-toncenter-sales-server.txt) confirms:

- All 180 manifest hashes and both offline Telegram schema pins passed.
- Go 1.26.11 Linux govulncheck v1.10.0 found no known vulnerabilities in its
  recorded `2026-11-24T15:56:00Z` database.
- All **116 Python contracts**, including actual gateway HTTP/OpenAPI, passed.
  All four synthetic indexed-sale CLI replays reported `source_requests: 0`.
- Go vet and `go test -race -count=1 ./...` passed in a network-disabled SDK
  container. Docker builds, including bundled fixture-based Go tests, passed.
- Foundation HTTP probes, rollback-only existing-database integrity checks,
  fresh-database migration replay and deployed synthetic-source contracts passed.
  No volume reset or applied-migration edit was used.
- All eight services were running, with published ports on `127.0.0.1` only.

The remote source archive, manifest, runner copy and extracted public SDK were
removed. The temporary owner-only local key copy, source package and empty
temporary directories were also removed; the original external key is unchanged.
All **162 non-doc source files** still matched the packaged hashes
after verification. The progress log was subsequently updated with the result;
final verification documents are excluded from the tested archive.

## Open gates

This does not complete Spike B or Phase 0. Approved code hashes/ABIs, sanitized
live sale fixtures, sold/cancelled lifecycle and pending/final event identity,
currency units, auctions/telemint/P2P, provider comparison and sustained budgets,
general slug mapping and measured on-chain share remain open. No source
freshness, production performance, external integration or deployment is claimed.
