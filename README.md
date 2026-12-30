# Falcn

An API-first collectibles data platform for gifts, usernames and +888 numbers.
The [project plan](lochin-project-plan.md) is the source of requirements. Work is
tracked against its phases in [implementation progress](docs/implementation-progress.md).

This checkout contains the Phase 0 foundation (exit assessed
**partially met** — see the
[assessment](docs/verification/2026-12-11-phase0-assessment.md)) plus the
Phase 1 **platform v0** slices: durable event log, projector, Postgres-backed
read API (collections/items/search/usernames/numbers), coverage, API-key
auth v0, snapshot statistics CLI and an embedded web shell. It has **no live
data**: no production pollers or backfill yet, no Typesense/Hot Index adapter
(ADR 0030 makes Typesense a stopgap only), and no media mirror (item media
fields are hotlink URLs only until rights clear).
No supplied SSH keys or Telegram sessions belong in this repository.

## Run the gateway

Requires Go 1.26.12 or a newer supported release. CI and Docker pin 1.26.12.

```powershell
go run ./services/api-gateway/cmd/gateway
```

In another terminal:

```powershell
Invoke-RestMethod http://127.0.0.1:8080/health/live
Invoke-RestMethod http://127.0.0.1:8080/v1/status
```

The default address is `127.0.0.1:8080`; override it with `LOCHIN_HTTP_ADDR`
or `-addr`. The embedded OpenAPI 3.1 contract is at `/v1/schema`.

| Endpoint | Current behavior |
|---|---|
| `/health/live` | `200`: the process is alive |
| `/health/ready` | `503`: no data projection is connected |
| `/v1/status` | `200`: explicit degraded state and implemented capabilities |
| `/v1/coverage` | `503` without `LOCHIN_DATABASE_URL`; with a projected database, `200` from one repeatable-read snapshot at the projector checkpoint (null denominators stay null, never invented) |
| `/v1/collections`, `/v1/collections/{id}`, `.../attributes` | `503` without a database; otherwise projected collections, detail with listings/floors and attribute facets |
| `/v1/items`, `/v1/items/{slug}`, `/v1/items/{slug}/history` | Projected items with exact-money listings and hotlink media URLs; `listed=`/`market=` filters |
| `POST /v1/items:search`, `POST /v1/items:batchGet` | v0 search DSL with disjunctive facets and listing floors; batch lookup by slug |
| `GET /v1/items/{slug}/media`, `POST /v1/media:resolve` | Hotlink-mode media (ADR 0035): upstream Fragment poster/Lottie URLs per projected slug; no artwork mirrored until rights clear |
| `/v1/usernames`, `/v1/numbers` (+ detail) | Projected username/+888 state reads |
| `/` | Embedded v0 web client shell (public; its API calls still need a key when auth is enabled) |
| `/v1/schema` | OpenAPI JSON, ETag and conditional GET |
| `/metrics` | Prometheus counters, latency histogram, uptime and readiness |

GET routes support `GET` and `HEAD`. Errors use RFC 9457 problem JSON. When
`LOCHIN_DATABASE_URL` is set and reachable, the executable wires the coverage,
items and names database sources; without it, data routes stay honest `503`
and readiness stays degraded — an empty database is never presented as 100%
coverage. When `LOCHIN_API_KEYS` is set, data routes require `X-API-Key` with
per-key in-memory rate limiting (v0). `/v1/status` reports
`live_ingestion: false` and `media_mirroring: false` until those exist.

## Local platform

Requires Docker Engine and the Compose plugin. Published ports bind to loopback.

```sh
docker compose up -d --build --wait
docker compose --profile platform up -d --build --wait --wait-timeout 180
```

The first command starts the gateway, PostgreSQL 16 and Redis. The second also
starts Typesense, ClickHouse and Redpanda, using roughly 8 GB of available RAM.
PostgreSQL initialization migrations run only when its volume is first initialized.
For existing volumes, apply new migrations once with `psql -v ON_ERROR_STOP=1`
after checking `schema_migrations`; initialization does not run them again.
The gateway remains intentionally unconnected to these services in Phase 0.

Default credentials in `.env.example` are for isolated local tests. Optional
overrides go in an untracked `.env`. Never publish this test configuration.
See [the runbook](ops/runbooks/foundation.md) and
[the test server guide](ops/server-testing.md).

## Check the work

The source-contract slice adds typed adapter observations and synthetic sources.
They are isolated from the public gateway. To start them, enable the `fixtures`
Compose profile and run `python ops/check-source-fixtures.py` with the development
dependencies installed. See [the fixture runbook](ops/runbooks/source-fixtures.md).
These tests do not measure real API limits or validate live source compatibility.

The schema-watch slice pins Telegram's official protocol metadata and verifies
it offline in CI. The nightly workflow proposes drift for review after merge.
Opt-in connection probes use external credentials and emit aggregates only.
See [source checks and Telegram login](ops/runbooks/source-checks.md).

The next TON slice adds a bounded Toncenter NFT/transaction/inclusion decoder,
with public-fact fixtures and deterministic replay. It retains no wallet or
message-body payload and publishes no ownership events. See
[Toncenter samples](ops/runbooks/toncenter-samples.md).

The [gift discovery tool](ops/runbooks/gift-discovery.md) starts from an existing
validated Telegram gift address, checks its exact NFT and reported parent through
Toncenter, and keeps only typed public asset facts. NFT indexes remain distinct
from Telegram gift numbers; this does not establish collection coverage or a
general name-to-slug parser.

The [gift membership check](ops/runbooks/gift-membership.md) uses saved discovery
evidence to query the NFT and its parent at one requested masterchain height.
The saved result can be replayed offline and records the provider's getter outcome.

The [indexed-sale check](ops/runbooks/toncenter-sales.md) binds one fixed-price
contract to an independently supplied NFT and retains exact source price/state
facts. Four synthetic variants replay offline; completed contracts have an
unavailable sold/cancelled outcome. Live compatibility, ABI approval, currency
units and canonical sale events remain open.

The [indexed-auction check](ops/runbooks/toncenter-auctions.md) adds separate
Getgems auction facts and six synthetic offline variants. Bidder identities
are discarded, bid integers remain exact and provider end/cancel flags do not
establish winners or settlements. ABI approval and live compatibility are open.

The [telemint asset check](ops/runbooks/toncenter-telemint.md) binds an explicit
username/+888 type and name to one NFT-as-auction address. Six synthetic variants
replay offline; bidder/beneficiary identities are excluded and lifecycle outcome
stays unavailable. Live compatibility and deployed ABI approval remain open.

The [pinned TON ABI/getter check](ops/runbooks/ton-abi-getters.md) records an
immutable official catalog reference for two families/three hashes and adds a
numeric getter projection that drops the bidder slot. Six synthetic samples
replay offline. Catalog matches do not verify deployed account code.

The [account-code check](ops/runbooks/ton-account-code.md) computes bounded TON
representation hashes and binds a two-request provider sample to one requested
masterchain block. One public NFT matched a pinned code hash; six synthetic states
and that normalized sample replay offline. Deployment proof and live auction
getter compatibility remain open; account storage and bidder identities are excluded.

The [pinned Getgems catalog](ops/runbooks/ton-getgems-catalog.md) records the
official fixprice-sale and auction code hashes (12 contracts) at the same
catalog revision as the telemint pin, with an offline verifier and Go hash
lookup. It is catalog-reference-only: no deployed-code proof, layout decoding
or live compatibility is claimed, and the official catalog has no Telegram
P2P contracts at that revision.

The [pinned Fragment catalog](ops/runbooks/ton-getgems-catalog.md) records the
official username/number collection and item code hashes at the same catalog
revision, confirming both mainnet collection addresses (including the +888
collection the plan previously marked presumed). Live block-bound code
captures for Getgems FixpriceSaleV3R3 and AuctionV3R3 matched their pinned
hashes after a v2 wire-format fix; deployment proof remains false.

The [block-bound auction getter](ops/runbooks/ton-auction-capture.md) connects the
code check to one numeric-only getter at the same requested masterchain height.
Nine synthetic states and one public exit-219 sample replay offline. Code-skip
conditions make two requests; an attempted getter makes three. No auction outcome
or cryptographic deployment proof is inferred, and bidder slots are discarded.

The [provider comparison](ops/runbooks/ton-provider-comparison.md) reads two heads
and aligns one common masterchain block. A bounded Toncenter/TonAPI sample matched
root/file hashes; seven synthetic states and saved observations replay offline.
Credentials stay outside the checkout. Different head times do not establish
provider lag, and this sample does not measure sustained limits or prove consensus.

The [provider head series](ops/runbooks/ton-provider-series.md) adds alternating
order, a fixed 24-request ceiling, first-error stop and replayed sample statistics.
One 12-round workstation baseline completed without observed errors/rate limits.
It does not select a production primary or establish sustained source budgets.

The [NFT provider comparison](ops/runbooks/ton-nft-comparison.md) binds two indexed
reads to one public NFT, excluding owners and metadata. One gift sample matched
NFT/parent/code/data hashes, while incompatible uint256/int64 index domains kept
the result partial. Nine synthetic cases and the recorded sample replay offline.

The [TonAPI NFT getter](ops/runbooks/tonapi-nft-getter.md) separately reads only
initialized/index/parent fields. One additional gift sample returned the full
uint256 index and expected parent, without retaining owner/content slots. The
indexed signed value is preserved unchanged, and chain verification remains false.

The [release-auction check](ops/runbooks/telegram-auctions.md) validates public
aggregate state while dropping bidder identities before serialization. Synthetic
active/pending, finished and conditional-response fixtures replay in Python and
Go; live auction compatibility and polling remain unmeasured.

The [Fragment purchase replay](ops/runbooks/telegram-collectibles.md) adds typed
username/+888 purchase facts with exact fiat and source crypto units. Its three
synthetic fixtures replay offline in Python and Go. Live capture, ownership and
profile linking are not enabled.

The [private owner boundary](ops/runbooks/private-identities.md) adds typed
broker-side AES-GCM encryption and default history/export redaction. Tests use
ephemeral synthetic keys only. A durable KMS/custody backend, sidecar and live
privacy integration remain required before personal data can be ingested.

The optional `--include-value` Telegram capture adds localized value info with
exact source minor units and a verified currency-exponent table. It retains UZS,
USD or another returned currency explicitly, and assumes no FX conversion.

An opt-in [Telegram measurement tool](ops/runbooks/telegram-measurements.md)
measures the four Spike A methods with shared pacing and a finite request cap.
It stores aggregate timings only, stops at the first error or flood wait, and
does not establish a production polling budget or persistent session pool.

```powershell
go vet ./...
go test -count=1 -cover ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
python ops/verify_ton_abi.py
python ops/telegram_schema_watch.py verify
python ops/telegram_schema_watch.py verify --watchlist api/upstream/telegram-auction-watchlist.json --pin api/upstream/telegram-auction-schema-pin.json
python -m venv .venv
.\.venv\Scripts\python.exe -m pip install -r requirements-dev.txt
.\.venv\Scripts\python.exe -m pip install -r requirements-probes.txt
.\.venv\Scripts\python.exe -m unittest discover -s tests/contract -v
```

On Linux, also run `go test -race ./...`. The Python suite builds a temporary
gateway, validates the OpenAPI document, and checks real HTTP responses against
JSON Schema. Python is a development dependency only. GitHub Actions prepares
Windows/Linux unit and contract checks and full-platform integration checks,
configured for pushes and PRs in the [private repository](https://github.com/falcnio/falcn).

The [2026-12-04 crypto review](docs/security/2026-12-04-crypto-review.md)
records current PQC guidance and the [crypto inventory](docs/security/cryptography-inventory.md).
The Go Toncenter client requires verified TLS 1.3 and retains Go's hybrid-key
exchange defaults. A peer can still negotiate classical TLS 1.3; local hybrid
tests do not establish provider or end-to-end post-quantum protection.

With the Compose stack running, database checks are:

```sh
docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U lochin -d lochin < tests/integration/postgres_constraints.sql
```

## Implementation boundaries

- `libs/`: exact money, canonical identifier shape, event metadata/payloads,
  durable event store, normalizer, projector, freshness, distinct-item
  coverage, the completeness planner (§6.9) and resale-sweep orchestration
  (§6.2.3), source contracts, TON decoders and the privacy/custody boundary.
- `api/`: the contract for implemented routes, embedded in the binary.
- `services/api-gateway/`: HTTP read API (v0) over the projected state, plus
  the embedded web shell.
- `ops/`: PostgreSQL baseline, observability templates and runbooks.
- `tests/`: live HTTP contract checks and database integrity checks.
- `tests/fakes/`: fixed synthetic catalog, gifts and chain observations with
  pagination, finality transitions and fault injection; no live source access.
- `docs/`: decision records, plan checkpoints and the remaining Phase 0 spikes.

Built since the foundation: typed event payloads with transactional sequence
assignment and durable storage, idempotent projections, source adapters and
replay fixtures, durable file key custody with a loopback broker, Postgres v0
search/collections/items/names reads, and daily snapshot statistics.
Still following the roadmap: production pollers and backfill (the decision
cores exist; the persistent scheduler and live adapters do not), the
Typesense stopgap/Hot Index search engines, Memory snapshots with `as_of`,
media mirroring, partner plane and deployment operations. No Phase 0
throughput or production SLO is claimed from these foundation tests.

Original gifts are available through the authenticated
`GET /v1/collections/{id}/original` and `GET /v1/collections:grid` endpoints.
The ID may be a collection ID, exact slug prefix or Telegram gift ID.
The original object includes the sticker document ID, MIME type, base
Stars price and Telegram catalog observation time. IDs and Stars are
decimal strings. A missing observation returns `original: null`.
Apply migration 010 before enabling these reads and the new catalog
event. A successful backfill catalog capture covers the full catalog
even when the resale sweep skips a collection.

Full-universe capture path (ADR 0042): `ops/run_backfill.py` sweeps each
collection's resale list to exhaustion, probes every missing number
1..issued, and writes a bundle that `scheduler -mode bundle -db-sink`
applies in minted-before-listing order — see
[the backfill runbook](ops/runbooks/backfill.md). A live run still needs
an operator-authorized Telegram session; bundles carry an explicit
`complete` flag and partial bundles never fabricate removals.
