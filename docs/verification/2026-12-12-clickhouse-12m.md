# Spike D ClickHouse reference at 12M — 2026-12-12

Run on the dedicated test server (`ubuntu@18.192.122.16`, 2 CPU /
7.6 GiB) against the `lochin-testing` ClickHouse container, using the
upgraded `ops/bench_clickhouse.sh` (nearest-rank percentiles, bounded
timeouts, count verification) and the server-side 12M dataset generated
from seed 20261211 (`~/bench/items12m.ndjson`, 3.0 GB). This completes
the ClickHouse contender reference at the plan's 12M scale; the earlier
1M reference numbers stand in the bounded benchmark record.

- Import: `documents=12000000` verified after bulk INSERT (no retry).
- Reps: 50 per query, sequential single client, **0 errors** on every
  query. Timings are integer ms and include per-rep `docker compose
  exec` client overhead (upper-bound reference, as documented in the
  harness); Q4 is true `LIKE` slug string-prefix, unlike Typesense
  token semantics.

| Query | mean ms | best ms | p50 ms | p95 ms | p99 ms |
|---|---:|---:|---:|---:|---:|
| Q1 facet browse | 2238 | 1037 | 1839 | 4161 | 4979 |
| Q1 floors | 979 | 559 | 820 | 1857 | 2124 |
| Q2 cross-attribute top-50 | 1289 | 732 | 1149 | 2779 | 3121 |
| Q3 owner lookup | 935 | 513 | 738 | 2008 | 2224 |
| Q4 slug prefix (LIKE) | 945 | 499 | 793 | 1834 | 2073 |

Raw log: `2026-12-12-clickhouse-12m.txt` (same directory). ClickHouse
remains a reference/rollup engine, not the interactive hot path
(plan §9.6); these numbers bound its role and do not change ADR 0030.
