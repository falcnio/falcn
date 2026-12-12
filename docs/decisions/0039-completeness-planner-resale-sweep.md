# ADR 0039: Completeness planner and resale sweep orchestration

Status: accepted for Phase 1 operational groundwork (decision cores;
the persistent scheduler and production adapters remain future work).
Date: 2026-12-11. Plan: §6.2.3, §6.9, §6.10, §16, §18, §20.1 Phase 1/2.

`libs/completeness` is the pure decision core of §6.9: given one
snapshot (issued supply, previous issued, known numbers, observed slug
prefix per collection) plus `STARGIFT_SLUG_INVALID` attempt records, it
returns bounded probe work — numbers above the previous denominator as
P1_MINT, remaining gaps as P2_BACKFILL, ordered mint-first then by gift
id and number — plus COVERAGE_GAP incidents and denominator-unavailable
skips. A null issued denominator plans nothing and fabricates no gap
count. Slugs come only from an observed prefix via `ids.GiftSlugFor`;
an unobserved prefix yields nil-slug work the caller must resolve by
sweep observation, never by guessing a title. Gap counting is exact
over gap intervals (O(known), not O(issued)) and counts deferred and
incident numbers, so it reconciles with `/v1/coverage`.

Retry interpretation recorded: after the 1st failure a number is
eligible again after 1 min, after the 2nd after 10 min, and after the
3rd it waits the plan's final 1 h delay and then becomes a
COVERAGE_GAP incident instead of being probed again. An observed item
supersedes its absent record. The planner persists nothing: enqueueing,
attempt storage, probing, and incident handling belong to the future
scheduler (§5.3, §6.10), whose Telegram budget is the approved
single-account 1 rps cap (ADR 0025) — no capacity or freshness SLO is
inferred from this slice.

`libs/resalepoll` drives one §6.2.3 resale sweep over a paged
`Source` boundary (the future Python Telethon adapter emits
`sources.Listing` pages; this package owns no session and no I/O).
Pages are walked in most-recently-repriced-first order until the
trailing consecutive-unchanged run — accumulated across pages, new
items at the head reset it — reaches the threshold (default 20), or
the source is exhausted. An early-terminated sweep is partial:
`listingdiff.Diff` runs against fetched items plus unfetched previous
items, so it can emit only created/price-changed, never a false
removal. Only a complete sweep diffs against the fetched set alone and
may emit removals. Scope violations (previous or observed listings for
another gift/market), non-advancing offsets, empty pages with more
claimed, and page-count overruns fail closed.

Limits (recorded, not hidden): the snapshot is in-memory, so the
future DB loader needs a streaming/counting variant before 12 M-item
operation (the gateway coverage source has the same known scaling
debt); no catalog, delisting, auction, or item-refresh loop calls
these cores yet; no live source was contacted for this slice.
