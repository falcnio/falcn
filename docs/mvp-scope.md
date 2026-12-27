# MVP delivery scope — owner direction, 2026-12-12

The owner explicitly asked to defer long-running, load-heavy work and
build a usable MVP. This is a delivery-scope amendment to the sequence in
`lochin-project-plan.md`; the original long-term requirements are retained.
The existing production/coverage/performance gates are not declared passed.

## Build now

Use the existing PostgreSQL public API and available collected gift data:

1. Find a collection or open an exact item slug.
2. Browse collection items with model/pattern/backdrop/listed filters.
3. See hotlinked posters and load another cursor page reliably.
4. Open item details, exact saved listing prices and recorded activity.
5. Keep empty/error states useful and collected-data limitations visible.
6. Support server-side API keys without putting them into browser code.

This first slice deliberately uses a load-more button and a plain grid.
Locale completion, richer search/sort and further pages can follow once
this path works. No new infrastructure is needed for this slice.

## Deferred from the MVP critical path

Full-universe backfill, ranks 51–151 sample campaigns, sustained source
trials, high-load/soak benchmarks, production Hot Index, render farm,
partner plane, full Memory snapshots/time travel, billing, Mini App/bot,
and production HA/security certification. These remain roadmap work.

Data defects from the live-state audit remain tracked; sampled prices
must not be presented as current or complete. Never infer missing supply,
ownership or freshness. Existing privacy and exact-money boundaries stay
in force. No new long-running capture is started as part of web delivery.

## Acceptance for this slice

Build/typecheck and a small synthetic browser/HTTP smoke: collection search,
attribute filtering, item details/activity, next-page success/error/retry,
and authenticated upstream requests with no browser key exposure. No
coverage percentage, throughput, freshness SLO or production-readiness
claim follows from these checks.
