# ADR 0030: Filter-engine gate — Typesense stopgap only, Hot Index required

Status: accepted as the bounded Spike D gate signal (not plan acceptance).
Date: 2026-12-11. Plan: §5.5, §9.6, §9.10, §20.2. Evidence:
[benchmark](../verification/2026-12-11-spike-d-benchmark.md).

The §5.5 gate promotes the custom Lochin Hot Index if Typesense misses
p99 ≤ 150 ms at 2,000 rps on 12M documents or facet floors cost too much.
This bounded run (1M synthetic documents, 2-CPU co-located client/server)
cannot certify the 12M/2,000-rps point, but the direction is already
decisive at 1/12 scale: sequential cross-collection filtered top-50
p99 = 276 ms, facet-floor `group_by` p99 = 148 ms, and 20-worker concurrency
collapsed to ~2.6 rps achieved. Scaling to 12M cannot improve those
numbers. The Go bitmap prototype on the same data answered the same suite
in 0.14–1.36 ms p50 (plain bitsets, shared-vocabulary caveat), showing the
target operations themselves are cheap when expressed as bitmap
intersection/popcount plus price-ordered walks.

Decision: Typesense remains acceptable **only** as the MVP adapter behind
the Index Service interface, restricted to narrow single-collection browse
with precomputed-floor fallback per §9.6 — not as the target engine. The
Hot Index build is required work (Phase 3, earlier if MVP browse misses
its targets). ClickHouse stays off the interactive path (§9.6), consistent
with its reference timings here.

Explicitly not claimed: 12M/50M acceptance, 500/2,000/5,000 rps load
certification, mutation-throughput results, or production latency. Those
remain Spike D completion evidence on appropriately sized hardware.

Completion note (2026-12-12): the bitmap prototype was rebuilt compact
(interned strings, dictionary-coded columns, in-process synthetic
generation, mutation API, brute-force property tests) and run on the
dedicated test server — 12M: build 18.4 s, facet p99 86.4 ms, floors
p50 3.1 ms; 50M (slug index skipped): build 27.6 s, facet p99 254.3 ms
on 2 CPUs ([local completion](../verification/2026-12-11-spike-d-local-completion.md)).
The Typesense and ClickHouse harnesses were fixed (streaming import,
nearest-rank percentiles, dual Q4 semantics reporting) and a 12M
Typesense retry was aborted pre-start because a parallel session's
stalled bench container held the test host ([external completion](../verification/2026-12-11-spike-d-external-completion.md)).
The gate decision is unchanged; 12M Typesense certification, sustained
mutation-stream evidence and 500–5,000 rps load certification remain open
on appropriately sized hardware.
