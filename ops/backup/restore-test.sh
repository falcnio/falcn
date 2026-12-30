#!/usr/bin/env bash
# Restore one dump into a throwaway database and check it.
# Usage: restore-test.sh <dump> <postgres_constraints.sql>
set -euo pipefail

dump="$(readlink -f "$1")"
constraints="$(readlink -f "$2")"
here="$(cd "$(dirname "$0")" && pwd)"

(cd "$(dirname "$dump")" && sha256sum -c "$(basename "$dump").sha256")

dc() { sudo docker compose -p lochin-testing -f "$here/restore-test.compose.yaml" "$@"; }
volume=lochin-testing_restore-data
if sudo docker volume inspect "$volume" >/dev/null 2>&1; then
  echo "$volume already exists; inspect it before removing" >&2
  exit 1
fi
cleanup() {
  dc rm -sf restore-postgres >/dev/null 2>&1 || true
  sudo docker volume rm "$volume" >/dev/null 2>&1 || true
}
trap cleanup EXIT

dc up -d restore-postgres
# The image's first-start server listens on the socket only, then restarts.
ready=0
for _ in $(seq 60); do
  if dc logs restore-postgres 2>&1 | grep 'PostgreSQL init process complete' >/dev/null &&
    dc exec -T restore-postgres pg_isready -q -U lochin -d lochin; then
    ready=1
    break
  fi
  sleep 2
done
[ "$ready" = 1 ] || { echo "restore database did not start" >&2; exit 1; }

start=$(date +%s)
dc exec -T restore-postgres pg_restore -U lochin -d lochin --exit-on-error --no-owner <"$dump"
echo "restore_seconds=$(($(date +%s) - start))"

sql() { dc exec -T restore-postgres psql -v ON_ERROR_STOP=1 -U lochin -d lochin "$@"; }
sql -At <<'SQL'
SELECT 'database_size=' || pg_size_pretty(pg_database_size(current_database()));
SELECT 'migration=' || max(version) FROM schema_migrations;
SELECT 'events=' || count(*) || ' max_seq=' || max(seq) FROM events;
SELECT 'items=' || count(*) FROM items;
SELECT 'listings=' || count(*) FROM listings;
SELECT 'names=' || count(*) FROM names;
SELECT 'collections=' || count(*) FROM collections;
SELECT 'invalid_indexes=' || count(*) FROM pg_index WHERE NOT indisvalid;
SELECT 'sequence_matches_events=' || (s.last_seq = (SELECT max(seq) FROM events)) FROM event_sequence s;
SQL
sql -q <"$constraints" >/dev/null
echo "constraints=passed"
