# Next phase plan: live poller (default order, familiar-run stop)

Status: **plan only** (owner direction 2026-12-13). Not implemented, not
deployed. The listing-only full read (`sort_by_num`, ADR 0042) stays
exactly as-is; this describes the later continuous-refresh phase.

## Why a second mode exists

Full reads walk gifts in `num` order so price changes cannot shift the
page window. Continuous refresh has the opposite need: Telegram's
default resale order is most-recently-repriced first, so a poller can
stop early once it meets a run of records it already knows — touching
only the changed head of the list instead of re-reading the whole
collection.

## Design

1. **Request shape:** `GetResaleStarGiftsRequest` WITHOUT `sort_by_num`
   (Telegram default order), same shared 1 rps bucket per account,
   one in flight, same broker/memory session discipline. Never a
   second session on an account (`AUTH_KEY_DUPLICATED`).
2. **Familiar-run stop:** walk pages in default order; count
   consecutive listings identical to the projected active set
   (slug + primary/secondary price, the `resalepoll` unchanged-run
   semantics, default threshold 20, plan §6.2.3). Stop the sweep at
   the threshold; the sweep is **partial** by construction and must
   never emit removals or missed-count increments.
3. **Diff:** reuse `listingdiff.Diff` semantics via `resalepoll.Sweep`
   (already implemented and tested): created/price-changed only on
   early stop; removals only from a complete sweep (delisting sweep
   or a `sort_by_num` full read with the two-consecutive-miss rule).
4. **Cadence classes (plan §6.10/§13.1):** hot collections every
   30–60 s of poller time (bounded by the shared budget), warm daily,
   cold weekly — scheduled by the Go scheduler's priority classes,
   not by fixed sleeps. The bundle worker's 10 s/300 s pause scheme
   is campaign machinery and does not carry over.
5. **Safety rails carry over unchanged:** flood wait parks the whole
   account for the provider wait + margin; >5% sanitization skips on
   a page stops the worker for review; 6 no-progress cycles stop;
   every fact journaled before the next call.
6. **Wire-up path:** the Go scheduler gains a live Telegram source
   behind the existing `resalepoll.Source` interface (the Python
   `ResalePageSource` already implements the page shape; the bridge
   is a sidecar emitting pages or an in-process adapter — decision
   at implementation time). `telegram-live` stays refused until that
   bridge exists and session custody is deployed.

## Explicitly unchanged

- Full-read (`sort_by_num`) bundle path, journal format, two-miss
  deactivation, skip-rate protection, 1 rps/account.
- No second Telegram session per account, ever.
