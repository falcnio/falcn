# ADR 0042: Full-universe backfill bundle (supply, custody, gap probing)

Status: accepted for Phase 1/2 backfill wiring. Live universe capture
remains an operator-run activity (authorized session, explicit bounds);
nothing here claims a completed backfill.
Date: 2026-12-12. Plan: §3.2, §6.2.3, §6.9–6.10, §7.5, §13.5, §20.1
Phase 1/2. Audit input: `docs/verification/2026-12-12-phase1-live-state-audit.md`.

## Problem

The live-state audit showed the Phase 1 sample was built only from
Telegram resale listings, and three facts needed for the plan's
"every issued gift, 1..end, where it lives, listed where" were lost
between the wire and the database:

1. **Supply denominators** — `availability_issued/total` were validated
   by the Python sanitizer then dropped in `normalize_gift`, so
   `/v1/coverage` denominators stayed null and the completeness
   planner had nothing to plan against.
2. **Custody** — the projector hardcoded `state=1 in_telegram` for
   every resale-seeded item, including on-chain/hosted gifts.
3. **Discovery order** — resale pages were consumed as listings only;
   gift objects (attributes/custody/supply) were discarded, and
   listings arriving before their item were silently skipped by the
   projector (757 Chill Flame observations), while repeated
   `listing.created` events froze first-seen prices (337 mismatches).

## Decisions

**Supply travels on catalog events.** Every unique-gift object carries
`issued/total`; normalize now emits them on the gift DTO, the runner
puts collection-level denominators in the bundle, and the loader emits
`catalog.supply_changed` before any item events. Denominators stay
null when unobserved — never inferred from counts or remains.

**Custody is presence-derived, identity-free.** From the pinned
`starGiftUnique` fields: burned flag → `burned`; `gift_address`
present → exported, split by `host_id` presence into
`hosted` vs `on_chain`; otherwise `in_telegram`. Only presence is
read — owner/host identity values never enter the wire, events, or
bundle (plan §16). `market_escrow` is never derived from a Telegram
observation. Legacy payloads without custody fall back to
burned-flag/NFT-presence in the projector, never to hosted.

**One bundle contract, minted-before-listing by construction.**
`ops/run_backfill.py` runs plan §6.9 order: catalog → resale sweep
to exhaustion (complete gift objects retained) → gap probing of
1..issued with the *observed* slug prefix via `getUniqueStarGift`
(STARGIFT_SLUG_INVALID recorded as absent facts for the planner's
1m/10m/1h schedule). `scheduler -mode bundle` converts a bundle to
events in catalog/supply → minted → listing-diff order and fails
closed on any listing without its gift, so the projector's
unknown-item skip is unreachable for bundle input. Bundle
`complete=false` (bound hit, flood abort, unobserved denominator or
prefix) diffs listings as fetched-plus-previous: created/price-changed
only, never fabricated removals (partial-dump audit defect).

**Projector price freshness.** `listing.created` on an active
(item, market) now updates price/currency/timestamps when its seq is
newer instead of `DO NOTHING`; `listed_at` keeps the earliest
observation. Serving adds plan §13.5 `freshness` + `is_stale` to item
and listing details (item target 60s, listing target 15s, §13.1), so
snapshot-age data is labeled instead of presented as live.

**Telegram is not the bulk path.** Per-item probing is only for gaps
after bulk sweep (plan §6.10: list endpoints and chain events carry
the hot path). TON enumeration still emits membership facts only —
NFT→slug binding via observed `gift_address` (present on bundle
gifts) joins chain facts to items; no slug is ever constructed from
an address or provider index. Venue listings beyond Telegram await
Getgems/Fragment chain decoding at scale and partner ingest
(MRKT/Portals); the bundle contract is Telegram-only by closed shape.

## Consequences / limits

- Existing projected rows keep first-seen state/price until a rebuild
  or re-emission with newer seq; the bundle loader is idempotent
  (deterministic event ids), so operator re-runs converge state.
- The runner is one-shot-per-invocation with explicit bounds; the
  continuous scheduler loop remains replay/fixture-based until the
  live MTProto bridge (session custody) is deployed. Re-running the
  bundle path with `-db-snapshot` is the MVP convergence loop.
- `complete=true` is a statement about one run's bounds being
  exhausted, not about upstream truth at read time; coverage still
  comes from projected issued vs known nums.
