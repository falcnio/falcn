# Spike A planning closure — 2026-12-11

Scope: Phase 0 Spike A (Telegram budget), **planning closure only** under
[ADR 0025](../decisions/0025-single-account-telegram-budget.md). This closure
accepts the recorded single-account baseline for Phase 0 planning. It does not
certify production capacity, does not introduce a persistent session, and does
not close any other Phase 0 spike. No new live login or source request was made
for this closure; all checks below are offline replays of the preserved reports.

## Evidence replayed (offline, 2026-12-11)

| Report | SHA-256 | Offline check |
|---|---|---|
| `2026-12-05-telegram-campaign-1rps.json` (10-minute, 5 collections, 10 items) | `c3a28221f6666dc9fe7935dddd74a357923af947d444e3eab61dfac925663721` | `measure_telegram_campaign.py --check` → `validated/completed`, 538 source calls |
| `2026-12-03-telegram-budget.json` (short baseline, 1 then 3 rps stages) | `7c7b1de603e9e50cf8183598efe41944a089de9b6c0d1102f2c4ee7648a7ed28` | `measure_telegram.py --check` → `validated/completed`, 162 source calls |

Both hashes match the digests recorded in the progress log. `--plan` reports
the default campaign budget (600 s at 1 rps, hard cap 606 reads) with zero
source requests. The historical raw reports keep `safe_rate_rps` and
`required_session_count` null and `spike_a_complete=false`; later scope
acceptance does not rewrite experiment-time conclusions (ADR 0025).

Verification run for this closure (local Windows workstation):

- `go vet ./...` — passed.
- `go test -count=1 ./...` — all packages passed.
- Python contract suite — 199 tests passed, including real HTTP/OpenAPI and the
  saved campaign-report replay.

## Accepted planning budget

- One dedicated account, one active session, **one request in flight**.
- Shared configured cap **1 request start/s** across the four profiled methods
  (`getStarGifts`, `getResaleStarGifts`, `getUniqueStarGift`, value info).
- Observed in the 600 s stage: **0.886528 starts/s achieved**, minimum spacing
  1.000006 s, 538 reads, zero observed source/schema errors or flood waits,
  logout confirmed. The cap is an operating choice, not a measured upstream
  ceiling: zero waits at ≤1 rps proves nothing about where waits begin.
- On a wait, auth failure, timeout or schema error: stop, respect the full
  wait, and mark affected Telegram-sourced data delayed/unavailable. Never
  switch accounts, rotate egress, or duplicate sessions to bypass a wait.

## Demand model at the 1-rps cap

Configured budget: 86,400 call-starts/day. Extrapolating the observed
0.886528 starts/s over a full day gives ≈76,600/day, but that rate is proven
only for ten minutes; sustained daily capacity remains unmeasured and the
sequential client is latency-bound (resale p50 ≈ 994 ms in the campaign).
Plan §6.10 priority shares applied to the cap: P0 30% ≈ 25,920/day,
P1 40% ≈ 34,560/day, P2 30% (borrowable) ≈ 25,920/day.

Calls/day for the plan's polling loops (§6.2.3) at their stated cadences:

| Loop | Cadence | Calls/day |
|---|---|---|
| Catalog (`getStarGifts`, mostly conditional) | every 30 s | 2,880 |
| Attribute catalog, top-20 collections | every 5 min | 5,760 |
| Attribute catalog, all 125 collections | every 5 min | 36,000 (42% of cap) |
| Value info, top-20 | every 60 s | 28,800 (33% of cap) |
| Resale first page, top-5 | every 60 s | 7,200 |
| Resale first page, top-20 | every 120 s | 14,400 |
| Resale first page, all 125 | every 900 s | 12,000 |

Consequences, stated plainly:

1. **MVP scope fits, with stretched cadences.** Example MVP allocation —
   catalog 2,880 + attribute catalog (top-20, hourly) 480 + value info
   (top-20, hourly) 480 + resale (top-5 every 60 s = 7,200; next 15 every
   300 s = 4,320) ≈ 15,360/day, about 18% of the cap, leaving headroom for
   P0/P1 item refresh, delisting sweeps and honest delays. The plan's
   5-minute/60-second cadences assumed a future multi-session budget and
   must be stretched under the single-account cap, not silently kept.
2. **Backfill must ride list endpoints and TON bulk.** 12M items by per-item
   calls alone would take ≈139 days at the cap; at 100 items per list call
   the same universe is 120,000 calls ≈ 1.4 days of the full cap (before
   latency, multi-page and early-termination effects). Per-item calls stay
   for gaps, verification and the hot set (§6.10).
3. **Full-universe freshness SLOs are not claimed.** Top-collection
   ≤5 s / ≤15 s Telegram-market freshness needs far more than 1 rps shared
   across all loops. Until higher-rate evidence exists, affected fields are
   labeled delayed. Production capacity, per-account/IP limits and safe
   ceilings remain follow-up evidence gates before any SLO claim.

## Closure checklist

- [x] Owner-approved single-account baseline (ADR 0025, 2026-12-05).
- [x] Preserved reports replay offline; hashes match the recorded digests.
- [x] Configured cap (1 rps, one in flight) distinguished from observed
      throughput (0.886528 starts/s) and from any unknown safe ceiling.
- [x] Demand model shows the Phase 1 MVP scope fits the cap with stretched
      cadences; full-catalog freshness is explicitly not claimed.
- [x] Limitations preserved in the raw reports (`spike_a_complete=false`).

Explicitly **not** part of this closure, and still required before the
corresponding claim: encrypted persistent session custody and lifecycle
(§6.2.2/§16) before any persisted session; repeated/higher-rate and
full-workload trials before any production capacity or freshness SLO claim.
Spikes B–F and the Phase 0 exit criteria remain open.
