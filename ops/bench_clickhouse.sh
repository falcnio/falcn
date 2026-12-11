#!/usr/bin/env bash
# Spike D ClickHouse reference benchmark (plan 9.10). Run on the test server
# from the repo root with the platform stack up:
#   bash ops/bench_clickhouse.sh /tmp/bench-items.ndjson lochin-testing 200
# Creates bench_items, imports NDJSON, runs Q1/Q1-floors/Q2/Q3/Q4 equivalents
# and prints median-of-reps timings in ms. Reference only (plan 9.6: not the
# interactive hot path).
set -euo pipefail
FILE="${1:?dataset NDJSON path required}"
PROJECT="${2:-lochin-testing}"
REPS="${3:-50}"
exec_compose=(sudo docker compose -p "$PROJECT" exec -T clickhouse clickhouse-client)
"${exec_compose[@]}" --query "DROP TABLE IF EXISTS bench_items"
"${exec_compose[@]}" --query "CREATE TABLE bench_items (id UInt32, slug String, collection UInt32, num UInt32, model LowCardinality(String), pattern LowCardinality(String), backdrop LowCardinality(String), price_usd_micro Int64, listed UInt8, market LowCardinality(String), owner String) ENGINE = MergeTree ORDER BY (collection, model, price_usd_micro)"
"${exec_compose[@]}" --query "INSERT INTO bench_items FORMAT JSONEachRow" < "$FILE"
"${exec_compose[@]}" --query "SELECT count() FROM bench_items FORMAT TSV"

run_timed() {
  local label="$1" query="$2"
  local best=999999999 total=0
  for _ in $(seq 1 "$REPS"); do
    local start end ms
    start=$(date +%s%N)
    "${exec_compose[@]}" --query "$query" > /dev/null
    end=$(date +%s%N)
    ms=$(( (end - start) / 1000000 ))
    total=$((total + ms))
    if (( ms < best )); then best=$ms; fi
  done
  printf '%s reps=%s mean_ms=%s best_ms=%s\n' "$label" "$REPS" $(( total / REPS )) "$best"
}

TOP=$( "${exec_compose[@]}" --query "SELECT collection FROM bench_items GROUP BY collection ORDER BY count() DESC LIMIT 1 FORMAT TSV" )
OWNER=$( "${exec_compose[@]}" --query "SELECT owner FROM bench_items LIMIT 1 FORMAT TSV" )
run_timed "q1_facet_browse" "SELECT model, pattern, backdrop, count() FROM bench_items WHERE collection = $TOP GROUP BY model, pattern, backdrop FORMAT Null"
run_timed "q1_floors" "SELECT model, min(price_usd_micro) FROM bench_items WHERE collection = $TOP AND listed = 1 GROUP BY model FORMAT Null"
run_timed "q2_cross_top50" "SELECT slug, price_usd_micro FROM bench_items WHERE listed = 1 AND model IN ('Model01','Model02') AND backdrop = 'Backdrop05' AND price_usd_micro BETWEEN 10000000 AND 500000000 ORDER BY price_usd_micro ASC LIMIT 50 FORMAT Null"
run_timed "q3_owner" "SELECT slug FROM bench_items WHERE owner = '$OWNER' LIMIT 50 FORMAT Null"
run_timed "q4_slug_prefix" "SELECT slug FROM bench_items WHERE slug LIKE 'Bench000-1%' LIMIT 50 FORMAT Null"
