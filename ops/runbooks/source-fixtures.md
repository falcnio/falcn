# Synthetic source fixtures

This is an isolated Phase 0 test harness. It never signs in to Telegram, calls a
chain provider, downloads media or writes observations to production storage.
The gateway remains degraded and coverage remains unavailable without a real
projection. Keep the `fixtures` profile off in production.

## Run and check

```sh
docker compose --profile platform --profile fixtures up -d --build --wait --wait-timeout 180
python ops/check-source-fixtures.py
```

Install `requirements-dev.txt` in a virtual environment before running the Python
checker. On the authorized server, add `-p lochin-testing` and use `sudo docker`;
the checker runs through `.venv/bin/python`. Do not reset existing volumes.

The synthetic servers bind to workstation/server loopback:

| Service | Base URL | Observation routes |
|---|---|---|
| `fake-telegram` | `http://127.0.0.1:18090` | `/__fixtures/v1/catalog`, `/__fixtures/v1/gifts/FixtureBloom-1` |
| `fake-ton` | `http://127.0.0.1:18091` | `/__fixtures/v1/transfers?limit=1` |

All successful observation responses have `Lochin-Fixture-Dataset` and a JSON
`fixture` marker with value `lochin-synthetic-v1`, plus `data`. Errors replace
`data` with a typed `error`. Health checks use `/health/live` and the same header.

The catalog accepts an opaque `hash`; a match returns `not_modified: true` and
an empty collection array, rather than replacement state. Gift lookup is case
sensitive. Transfer responses carry explicit nullable `next_cursor` values.
This cursor protocol is for deterministic fixtures, not public API pagination.

## Failure scenarios

Set `Lochin-Fixture-Fault` on an observation request:

| Value | Result |
|---|---|
| `flood_wait` | 429, `FLOOD_WAIT`, 2,500 ms retry interval |
| `session_revoked` | 401, `SESSION_REVOKED`, no automatic retry |
| `provider_outage` | 503, `SOURCE_UNAVAILABLE`, 1,000 ms retry interval |
| `malformed_payload` | 200 with an unsupported shape, rejected by the typed client |

These are synthetic conditions; the intervals are not measured Telegram or TON
rate limits. The fixture client returns the classification after one request.
The real scheduler and session pool are not implemented yet.

## Diagnose

- Inspect `docker compose --profile fixtures logs --tail=100 fake-telegram fake-ton`.
- If markers are missing, check that the client is pointed at this harness.
  Never loosen marker validation to accept a real upstream API.
- If a contract rejects data, check schema version, required fields and source
  family. Do not log or persist raw bodies that might contain private fields.
- If a fixture changes, update JSON Schema/Go contracts together, rerun Go and
  Python checks, and increment the dataset version when behavior changes.
- Use `go test -race ./...` on Linux. The concurrent handlers share only immutable
  fixture data. Platform CI also exercises the packaged binaries over HTTP.

To stop only the two fake sources while keeping the platform running:

```sh
docker compose --profile fixtures stop fake-telegram fake-ton
```
