#!/usr/bin/env bash
# Run on an already-started, isolated Phase 0 stack. No volume resets.
# Ports below are the Compose defaults hardcoded as before (HTTP 8080,
# Typesense 8108, PostgreSQL 5432); CI uses those defaults. The fresh
# database is migrated with the Go migration runner (services/migrate),
# so this script now requires Go on PATH. The runner never drops anything;
# the trap below drops only this script's own lochin_check_* database.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
project="${1:-lochin-dev}"
if [[ ! "$project" =~ ^[a-z0-9][a-z0-9_-]*$ ]]; then
  printf 'Invalid Compose project name\n' >&2
  exit 2
fi
# Checks never read outside sites.
export LOCHIN_FRAGMENT_COLLECT=off
compose=(docker compose -p "$project")
"${compose[@]}" --profile platform config --quiet
curl -fsS http://127.0.0.1:8080/health/live
curl -fsS --retry 20 --retry-connrefused --retry-delay 2 http://127.0.0.1:8108/health
ready_status="$(curl -sS -o /dev/null -w '%{http_code}' "http://127.0.0.1:8080/health/ready")"
if [[ "$ready_status" != 503 ]]; then
  printf 'Unexpected foundation status for health/ready: %s\n' "$ready_status" >&2
  exit 1
fi
# No API keys are configured in the Compose stack and the insecure
# no-auth opt-out is not set, so data routes fail closed with 401
# before any database check.
coverage_status="$(curl -sS -o /dev/null -w '%{http_code}' "http://127.0.0.1:8080/v1/coverage")"
if [[ "$coverage_status" != 401 ]]; then
  printf 'Unexpected foundation status for v1/coverage: %s (want 401 unauthenticated)\n' "$coverage_status" >&2
  exit 1
fi
"${compose[@]}" exec -T postgres psql -v ON_ERROR_STOP=1 -U lochin -d lochin < tests/integration/postgres_constraints.sql

# Create a separate empty database to test the full migration sequence as well
# as the existing volume. Register cleanup only after successful creation, so
# an existing database can never be deleted by a failed create attempt.
test_db="lochin_check_$$"
"${compose[@]}" exec -T postgres createdb -U lochin "$test_db"
cleanup() { "${compose[@]}" exec -T postgres dropdb -U lochin --if-exists "$test_db"; }
trap cleanup EXIT
# Apply 001-006 with the migration runner, from the host over the loopback
# published port. POSTGRES_PASSWORD falls back to the Compose default for
# isolated local tests (see .env.example); override it to match a custom
# .env. The DSN is never printed. A second runner pass proves idempotency:
# every migration must skip, with no checksum drift.
runner_dsn="postgres://lochin:${POSTGRES_PASSWORD:-lochin-local-only}@127.0.0.1:5432/${test_db}?sslmode=disable"
LOCHIN_DATABASE_URL="$runner_dsn" go run ./services/migrate/cmd/migrate -dir ops/postgres
LOCHIN_DATABASE_URL="$runner_dsn" go run ./services/migrate/cmd/migrate -dir ops/postgres
"${compose[@]}" exec -T postgres psql -v ON_ERROR_STOP=1 -U lochin -d "$test_db" < tests/integration/postgres_constraints.sql
# The gift history stores against the freshly migrated database (ADR 0045, 0046).
LOCHIN_TEST_DATABASE_URL="$runner_dsn" go test -count=1 -run '^(TestDBFragmentStoreKeepsGiftHistory|TestDBChainStoreKeepsGiftHistory)$' -v ./services/api-gateway/
"${compose[@]}" exec -T postgres psql -v ON_ERROR_STOP=1 -U lochin -d lochin -c 'TABLE schema_migrations;'
printf 'Foundation HTTP probes, existing-database constraints and fresh-database migration replay passed.\n'
