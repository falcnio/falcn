# ADR 0036: Competitive positioning after Gift Asset teardown

Status: accepted for Phase 0/1 planning.
Date: 2026-12-11. Plan: §1, §2.2, §9, §11, §20.2 Spike F. Evidence:
[teardown](../verification/2026-12-11-spike-f-teardown.md).

Gift Asset's actual OpenAPI surface (41 gift-only operations, X-API-Key,
zero component schemas) is broader than its marketing-era "~22 endpoints"
suggestion in analytics/prices (batch floor resolution, per-provider sales
reconciliation, deals, valuation/health indexes), but it has no generic
faceted search, no usernames/+888 coverage, no coverage/completeness
endpoint, no Memory/as_of/snapshots, no changefeed/webhooks/streaming in
spec, and only per-gift `last_updated_at` freshness with float example
prices.

Positioning stands, narrowed: Lochin's defensible core is provable
completeness, Memory with as_of reads, generic any-combination filtering
with facet floors, multi-asset scope, exact money, per-field
freshness/provenance, and the two-way partner plane. Priorities adjust:
(1) keep floors/price reads first among Phase 1 endpoints (already shipped
v0), (2) treat analytics indexes as later product work, not moat,
(3) match the batch-floors ergonomics (scoped resolve) in the search API
design, (4) do not compete on username-based owner lookup breadth without
privacy review (§16) — the competitor exposes user inventories by
Telegram username, which Lochin's encrypted-owner design deliberately
does not.

Re-run this teardown when Gift Asset publishes a materially new spec
version; marketing claims alone do not update this decision.
