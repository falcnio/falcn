#!/usr/bin/env bash
# Spike D ClickHouse reference benchmark (plan 9.10). Run on the test server
# from the repo root with the platform stack up:
#   bash ops/bench_clickhouse.sh /tmp/bench-items.ndjson lochin-testing 200
#   bash ops/bench_clickhouse.sh /tmp/bench-items.ndjson lochin-testing 200 12000000
# Creates bench_items, imports NDJSON, runs Q1/Q1-floors/Q2/Q3/Q4 equivalents
# and prints nearest-rank p50/p95/p99 (plus the original mean/best) in ms.
# Optional 4th argument: expected document count (1000000 or 12000000);
# a mismatch aborts before the timed queries. Reference only (plan 9.6: not
# the interactive hot path).
#
# Caveats that bound every number printed here:
# - Each timed rep spawns a fresh `docker compose exec` clickhouse-client,
#   so timings include per-query docker-exec/client overhead (retained from
#   the original harness; treat values as upper-bound reference timings).
# - Timings are integer milliseconds (date +%s%N truncated to ms).
# - Q4 here is TRUE slug string-prefix (`slug LIKE 'Bench000-1%'`).
#   Typesense token search (ops/bench_typesense.py) is different semantics;
#   do not compare Q4 hit counts across engines as if equal.
# - Queries are sequential single-client reps: no rps/load certification.
#
# Bounds (env-overridable, defaults preserve prior behaviour):
#   BENCH_TIMEOUT_S         per-query timeout seconds        (default 120)
#   BENCH_IMPORT_TIMEOUT_S  import timeout seconds           (default 1800)
#   BENCH_QUERY_RETRIES     retries per SELECT rep, max 3    (default 1)
# The bulk INSERT is never retried automatically (a blind retry after a
# partial insert would duplicate rows); it fails cleanly instead.
set -uo pipefail

FILE="${1:?dataset NDJSON path required}"
PROJECT="${2:-lochin-testing}"
REPS="${3:-50}"
EXPECTED="${4:-}"
TIMEOUT_S="${BENCH_TIMEOUT_S:-120}"
IMPORT_TIMEOUT_S="${BENCH_IMPORT_TIMEOUT_S:-1800}"
QUERY_RETRIES="${BENCH_QUERY_RETRIES:-1}"

fail() { printf 'ERROR %s\n' "$*" >&2; exit 1; }

[[ -s "$FILE" ]] || fail "dataset file missing or empty: $FILE"
[[ "$REPS" =~ ^[0-9]+$ ]] && (( REPS > 0 )) || fail "REPS must be a positive integer, got: $REPS"
[[ "$TIMEOUT_S" =~ ^[0-9]+$ ]] && (( TIMEOUT_S > 0 )) || fail "BENCH_TIMEOUT_S must be a positive integer, got: $TIMEOUT_S"
[[ "$IMPORT_TIMEOUT_S" =~ ^[0-9]+$ ]] && (( IMPORT_TIMEOUT_S > 0 )) || fail "BENCH_IMPORT_TIMEOUT_S must be a positive integer, got: $IMPORT_TIMEOUT_S"
if [[ -n "$EXPECTED" ]]; then
  [[ "$EXPECTED" =~ ^[0-9]+$ ]] && (( EXPECTED > 0 )) || fail "expected count must be a positive integer, got: $EXPECTED"
fi
[[ "$QUERY_RETRIES" =~ ^[0-9]+$ ]] || fail "BENCH_QUERY_RETRIES must be a non-negative integer, got: $QUERY_RETRIES"
(( QUERY_RETRIES > 3 )) && QUERY_RETRIES=3

exec_compose=(sudo docker compose -p "$PROJECT" exec -T clickhouse clickhouse-client)

# Run the client under `timeout` when available (coreutils on the server);
# fall back to an unbounded call only where timeout(1) is absent.
run_client() {
  local limit="$1"; shift
  if command -v timeout >/dev/null 2>&1; then
    timeout -k 5s "${limit}s" "${exec_compose[@]}" "$@"
  else
    "${exec_compose[@]}" "$@"
  fi
}

printf 'bench_clickhouse project=%s reps=%s timeout_s=%s import_timeout_s=%s query_retries=%s\n' \
  "$PROJECT" "$REPS" "$TIMEOUT_S" "$IMPORT_TIMEOUT_S" "$QUERY_RETRIES"
printf 'NOTE per-rep docker-exec overhead included; nearest-rank percentiles; Q4 LIKE = true slug string-prefix (Typesense token semantics differ)\n'

run_client "$TIMEOUT_S" --query "DROP TABLE IF EXISTS bench_items" \
  || fail "DROP TABLE bench_items failed"
run_client "$TIMEOUT_S" --query "CREATE TABLE bench_items (id UInt32, slug String, collection UInt32, num UInt32, model LowCardinality(String), pattern LowCardinality(String), backdrop LowCardinality(String), price_usd_micro Int64, listed UInt8, market LowCardinality(String), owner String) ENGINE = MergeTree ORDER BY (collection, model, price_usd_micro)" \
  || fail "CREATE TABLE bench_items failed"
if ! run_client "$IMPORT_TIMEOUT_S" --query "INSERT INTO bench_items FORMAT JSONEachRow" < "$FILE"; then
  fail "INSERT from $FILE failed or timed out after ${IMPORT_TIMEOUT_S}s (not retried: duplicate risk)"
fi
COUNT=$(run_client "$TIMEOUT_S" --query "SELECT count() FROM bench_items FORMAT TSV") \
  || fail "SELECT count() failed"
printf 'documents=%s\n' "$COUNT"
if [[ -n "$EXPECTED" && "$COUNT" != "$EXPECTED" ]]; then
  fail "document count mismatch: expected=$EXPECTED actual=$COUNT"
fi

FAILURES=0

# Nearest-rank index (0-based) for integer percent p over n samples:
# rank = ceil(p*n/100), idx = rank-1, clamped to [0, n-1].
nearest_rank_idx() {
  local p="$1" n="$2" rank
  rank=$(( (p * n + 99) / 100 ))
  (( rank < 1 )) && rank=1
  (( rank > n )) && rank=n
  printf '%s' $(( rank - 1 ))
}

run_timed() {
  local label="$1" query="$2"
  local samples=() errors=0 attempt start end ms
  for _ in $(seq 1 "$REPS"); do
    local ok=0
    for ((attempt = 0; attempt <= QUERY_RETRIES; attempt++)); do
      start=$(date +%s%N)
      if run_client "$TIMEOUT_S" --query "$query" >/dev/null 2>&1; then
        end=$(date +%s%N)
        ms=$(( (end - start) / 1000000 ))
        samples+=("$ms")
        ok=1
        break
      fi
    done
    (( ok == 0 )) && errors=$((errors + 1))
  done
  if (( ${#samples[@]} == 0 )); then
    printf '%s reps=%s samples=0 errors=%s status=FAILED (all reps failed or timed out)\n' "$label" "$REPS" "$errors"
    FAILURES=$((FAILURES + 1))
    return 0
  fi
  local sorted best total=0 mean
  mapfile -t sorted < <(printf '%s\n' "${samples[@]}" | sort -n)
  best="${sorted[0]}"
  for v in "${sorted[@]}"; do total=$((total + v)); done
  mean=$(( total / ${#sorted[@]} ))
  local n="${#sorted[@]}"
  printf '%s reps=%s samples=%s errors=%s mean_ms=%s best_ms=%s p50_ms=%s p95_ms=%s p99_ms=%s\n' \
    "$label" "$REPS" "$n" "$errors" "$mean" "$best" \
    "${sorted[$(nearest_rank_idx 50 "$n")]}" \
    "${sorted[$(nearest_rank_idx 95 "$n")]}" \
    "${sorted[$(nearest_rank_idx 99 "$n")]}"
  (( errors > 0 )) && FAILURES=$((FAILURES + 1))
  return 0
}

TOP=$(run_client "$TIMEOUT_S" --query "SELECT collection FROM bench_items GROUP BY collection ORDER BY count() DESC LIMIT 1 FORMAT TSV") \
  || fail "SELECT top collection failed"
OWNER=$(run_client "$TIMEOUT_S" --query "SELECT owner FROM bench_items LIMIT 1 FORMAT TSV") \
  || fail "SELECT owner example failed"
[[ -n "$TOP" && -n "$OWNER" ]] || fail "empty TOP/OWNER derived from dataset (TOP='${TOP:-}' OWNER_present=$([[ -n "$OWNER" ]] && echo yes || echo no))"
printf 'top_collection=%s\n' "$TOP"

run_timed "q1_facet_browse" "SELECT model, pattern, backdrop, count() FROM bench_items WHERE collection = $TOP GROUP BY model, pattern, backdrop FORMAT Null"
run_timed "q1_floors" "SELECT model, min(price_usd_micro) FROM bench_items WHERE collection = $TOP AND listed = 1 GROUP BY model FORMAT Null"
run_timed "q2_cross_top50" "SELECT slug, price_usd_micro FROM bench_items WHERE listed = 1 AND model IN ('Model01','Model02') AND backdrop = 'Backdrop05' AND price_usd_micro BETWEEN 10000000 AND 500000000 ORDER BY price_usd_micro ASC LIMIT 50 FORMAT Null"
run_timed "q3_owner" "SELECT slug FROM bench_items WHERE owner = '$OWNER' LIMIT 50 FORMAT Null"
run_timed "q4_slug_prefix" "SELECT slug FROM bench_items WHERE slug LIKE 'Bench000-1%' LIMIT 50 FORMAT Null"

if (( FAILURES > 0 )); then
  printf 'ERROR %s query group(s) had failed reps (see status/errors above); partial results printed\n' "$FAILURES" >&2
  exit 1
fi
exit 0
