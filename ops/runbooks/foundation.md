# Foundation gateway and platform

Applies to Phase 0 only. Plan references: §15, §17, §20.4.

## Expected state

`/health/live` is 200. `/v1/status` reports `degraded` in `foundation` mode.
`/health/ready` and `/v1/coverage` are 503 until a reviewed projection is connected
and the coverage capability is enabled. Do not change those results to 200 to
silence monitoring. Never replace missing observations with fixtures.

`Lochin-Request-Id` is server-generated. Index sequence and lag headers appear
only when a successful coverage source supplies a consistent watermark.
Metrics labels contain bounded routes, never raw paths, IPs, owners or query text.
Errors returned to clients do not contain backend exception messages.

## Start and inspect

```sh
docker compose --profile platform up -d --build --wait --wait-timeout 180
docker compose --profile platform ps
docker compose logs --tail=100 gateway postgres
curl -fsS http://127.0.0.1:8080/health/live
curl -fsS http://127.0.0.1:8080/v1/status
curl -fsS http://127.0.0.1:8080/metrics
```

Database checks, in Bash:

```sh
docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U lochin -d lochin < tests/integration/postgres_constraints.sql
```

The check runs in a transaction and rolls back its fixtures. Do not run it
against a populated production database; it is for the dedicated test stack.
PostgreSQL initialization scripts run only on first creation of its volume.
A failed schema migration must be diagnosed from logs, not repaired by deleting
data. Never run `down -v` as routine troubleshooting.

For HTTP probes plus both existing-volume constraints and a fresh-database
migration replay, run `bash ops/check-foundation.sh lochin-dev`. It creates a
uniquely named temporary database and removes only that database on exit.

## Symptoms and response

| Symptom | Response |
|---|---|
| Liveness fails | Inspect gateway process logs and container exit/health state; verify listen address and port collision |
| Readiness/coverage is 503 in Phase 0 | Expected; check feature configuration and projection implementation before promotion |
| Database unhealthy | Inspect init logs and schema migration version; verify resources, credentials and volume state |
| Platform fails on a small machine | Start the core stack without the `platform` profile; do not claim benchmark results from reduced resources |
| Typesense startup delayed | Poll `/health` before tests; its container has no built-in Compose health check in this baseline |
| New parser or normalizer is planned | Read §6, §7, §8, §16 and §18 first; add typed payload, replay, privacy and source contract checks |

## Observability

`ops/observability/prometheus.yml` and `alerts.yml` are importable templates for
a Prometheus instance on the Compose network. Import `gateway-dashboard.json`
into Grafana and select its Prometheus data source. Monitoring servers are not
started by this baseline. `LochinProjectionUnavailable` is expected to fire in
this foundation; enable paging only for an environment expected to serve data.

HTTP counters and duration histogram support error-rate and latency inspection.
The liveness microbenchmark is a regression smoke check, not a filter benchmark
or proof of any production target. Trace export, per-source lag dashboards,
production SLO alerts and cost telemetry remain roadmap work.

## Shutdown and persistence

```sh
docker compose --profile platform down
```

This stops this Compose project and keeps its named data volumes. Use a unique
project name for CI/server tests. Cleanup of unrelated Docker resources, volume
pruning and cloud firewall changes are outside this runbook.
