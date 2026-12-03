#!/usr/bin/env bash
# Run on an already-started, isolated Phase 0 stack. No volume resets.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
project="${1:-lochin-dev}"
if [[ ! "$project" =~ ^[a-z0-9][a-z0-9_-]*$ ]]; then
  printf 'Invalid Compose project name\n' >&2
  exit 2
fi
compose=(docker compose -p "$project")
"${compose[@]}" --profile platform config --quiet
curl -fsS http://127.0.0.1:8080/health/live
curl -fsS --retry 20 --retry-connrefused --retry-delay 2 http://127.0.0.1:8108/health
for endpoint in health/ready v1/coverage; do
  status="$(curl -sS -o /dev/null -w '%{http_code}' "http://127.0.0.1:8080/$endpoint")"
  if [[ "$status" != 503 ]]; then
    printf 'Unexpected foundation status for %s: %s\n' "$endpoint" "$status" >&2
    exit 1
  fi
done
"${compose[@]}" exec -T postgres psql -v ON_ERROR_STOP=1 -U lochin -d lochin < tests/integration/postgres_constraints.sql

# Create a separate empty database to test the full migration sequence as well
# as the existing volume. Register cleanup only after successful creation, so
# an existing database can never be deleted by a failed create attempt.
test_db="lochin_check_$$"
"${compose[@]}" exec -T postgres createdb -U lochin "$test_db"
cleanup() { "${compose[@]}" exec -T postgres dropdb -U lochin --if-exists "$test_db"; }
trap cleanup EXIT
for migration in ops/postgres/*.sql; do
  "${compose[@]}" exec -T postgres psql -v ON_ERROR_STOP=1 -U lochin -d "$test_db" < "$migration"
done
"${compose[@]}" exec -T postgres psql -v ON_ERROR_STOP=1 -U lochin -d "$test_db" < tests/integration/postgres_constraints.sql
"${compose[@]}" exec -T postgres psql -v ON_ERROR_STOP=1 -U lochin -d lochin -c 'TABLE schema_migrations;'
printf 'Foundation HTTP probes, existing-database constraints and fresh-database migration replay passed.\n'
