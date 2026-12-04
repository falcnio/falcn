# Lochin

An API-first collectibles data platform for gifts, usernames and +888 numbers.
The [project plan](lochin-project-plan.md) is the source of requirements. Work is
tracked against its phases in [implementation progress](docs/implementation-progress.md).

This checkout contains the **first Phase 0 foundation**, not the public MVP.
It has no live data, source credentials, search engine adapter, or media mirror.
No supplied SSH keys or Telegram sessions belong in this repository.

## Run the gateway

Requires Go 1.26.5 (or a compatible Go 1.26 patch release).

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
| `/v1/coverage` | `503`: never invents coverage for an unknown universe |
| `/v1/schema` | OpenAPI JSON, ETag and conditional GET |
| `/metrics` | Prometheus counters, latency histogram, uptime and readiness |

All support `GET` and `HEAD`. Errors use RFC 9457 problem JSON. Coverage has a
tested source interface and feature gate, but the executable does not connect it
to an empty database and pretend that a missing catalog means 100% coverage.
The current endpoints expose process metadata only; API keys and rate limiting
are required before the data API is enabled in Phase 1.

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
python ops/telegram_schema_watch.py verify
python -m venv .venv
.\.venv\Scripts\python.exe -m pip install -r requirements-dev.txt
.\.venv\Scripts\python.exe -m pip install -r requirements-probes.txt
.\.venv\Scripts\python.exe -m unittest discover -s tests/contract -v
```

On Linux, also run `go test -race ./...`. The Python suite builds a temporary
gateway, validates the OpenAPI document, and checks real HTTP responses against
JSON Schema. Python is a development dependency only. GitHub Actions prepares
Windows/Linux unit and contract checks and full-platform integration checks,
configured for pushes and PRs in the [private repository](https://github.com/lochin-app/lochin).

With the Compose stack running, database checks are:

```sh
docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U lochin -d lochin < tests/integration/postgres_constraints.sql
```

## Implementation boundaries

- `libs/`: exact money, canonical identifier shape, event metadata, freshness,
  and distinct-item coverage calculations.
- `api/`: the contract for implemented routes, embedded in the binary.
- `services/api-gateway/`: HTTP foundation and projection boundary.
- `ops/`: PostgreSQL baseline, observability templates and runbooks.
- `tests/`: live HTTP contract checks and database integrity checks.
- `tests/fakes/`: fixed synthetic catalog, gifts and chain observations with
  pagination, finality transitions and fault injection; no live source access.
- `docs/`: decision records, plan checkpoints and the remaining Phase 0 spikes.

Production source adapters, payload schemas, global sequence assignment, durable
event storage, encryption and crypto-shredding, Typesense search, media and web
surfaces follow the roadmap. No Phase 0 throughput or production SLO is claimed
from these small foundation tests.
