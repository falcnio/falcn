# Spike D filter benchmark (bounded scale) — 2026-12-11

Plan §9.10 contenders on one synthetic dataset, run on the dedicated Ubuntu
server (2 CPU, 7.6 GiB RAM; Typesense/ClickHouse from the Compose platform,
client and servers co-located on the same host). Dataset:
`ops/benchdata/generate.py` seed 20261211, 1,000,000 items, 125 collections
(Zipf sizes), ~8% listed. This is **1/12 of the plan's 12M dataset** and no
500/2,000/5,000 rps certification was attempted; numbers below are a bounded
go/no-go signal, not acceptance evidence.

## Results (milliseconds; nearest-rank percentiles)

| Query | Bitmap prototype (Go, in-process) | Typesense sequential | Typesense 20 workers | ClickHouse (mean, 20 reps) |
|---|---:|---:|---:|---:|
| Q1 facet browse | p50 1.36 / p99 3.13 | p50 38.7 / p99 100 | — | 292 |
| Q1 facet floors | p50 0.14 / p99 0.25 | p50 73.6 / p99 148 (`group_by`) | — | 256 |
| Q2 cross-attr top-50 | p50 0.28 / p99 0.49 | p50 136 / p99 276 | p50 7,922 (2.6 rps achieved) | 619 |
| Q3 owner lookup | ~0.0002 (posting list) | p50 3.4 / p99 5.5 | — | 935 |
| Q4 slug prefix/text | p50 0.20 / p99 0.29 (25,979 prefix hits) | p50 1.6 / p99 3.1 (4 token hits — different semantics) | — | 784 (`LIKE`) |

Build/import: bitmap build 9.9 s, 387 MB heap (plain bitsets, 189 bitmaps);
Typesense import 127 s for 1M documents (first run; 6 boundary-line parse
failures from the initial multipart script, since fixed to raw NDJSON —
documents still 1,000,000).

## Caveats that bound the conclusion

- Co-located client+server on 2 CPUs depresses Typesense concurrency most;
  treat 2.6 rps as "collapses under trivial concurrency on this box," not a
  production throughput figure.
- Bitmap vocabulary is shared across collections (20 models) where reality
  has ~7,940 per-collection models; plain bitsets would grow and need
  Roaring-style compression. Intersection/popcount operation costs are the
  transferable signal.
- Typesense slug text search does not implement slug-prefix semantics
  (token hits ≠ prefix hits); a slug-prefix field/structure would be needed.
- ClickHouse timings include per-query `docker exec` client overhead.

See [ADR 0030](../decisions/0030-filter-engine-gate.md) for the gate call.

## Addendum: 12M attempt (2026-12-11, same server)

Dataset regenerated streaming (generator fixed after an OOM from buffering
12M dicts): 12,000,000 items, 3.0 GB NDJSON in 2m28s.

- **Bitmap prototype at 12M** (needed `GOMEMLIMIT=3500MiB`; prototype stores
  full Items so 4.4 GB heap overstates the production Hot Index target):
  build 165 s; facet browse p50 26.5 ms / p99 48.8 ms; facet floors p50
  3.1 ms; cross-attribute top-50 p50 6.4 ms / p99 7.2 ms; slug prefix p50
  7.9 ms. All sequential latencies remain well within NFR-01 at plan scale.
- **Typesense at 12M did not complete**: the single-node import (container
  memory limit 1.5 GiB from compose) stalled — after ~20 min the client was
  still blocked on the import response, health reported not-ready/lagging,
  CPU ~0.3%. The attempt was aborted and the container restarted (raft
  replaying lagging entries at last check). This is evidence about this
  test box/compose limits, not a production Typesense measurement; the
  1M gate signal in ADR 0030 stands and 12M certification remains open on
  appropriately sized hardware.
