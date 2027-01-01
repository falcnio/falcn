# Speed and owner profiles: build plan

Date: 2026-12-30. Status: **proposal, not approved, nothing built**.
Requirements stay in [the project plan](../lochin-project-plan.md) (§9, §11.3,
§14, §16, §19.1). This file only orders the work.

## Goal

1. Pages and filters feel fast.
2. A user opens a gift, clicks its owner, and sees that owner's public profile,
   the gifts they display, and their prices.

## Starting point (read from production, 2026-12-30)

| Fact | Value |
|---|---|
| Server | 2 CPUs, 1.9 GiB RAM, 58 GB disk (26 GB free) |
| Database | about 6 GB, of which `events` is about 5 GB (6.8M rows) |
| Gifts stored | 920,401 of about 12.2M issued (about 7%) |
| Gifts checked in the last 24 h | 21,694 |
| Active listings | 919,090 |
| Telegram owners stored | 0 (5 TON wallet owners) |
| Database dumps in `~/falcn-backups` | none found |
| Latest applied migration | 009 (010 is local only) |

Not measured: current page and API latency in production.

## Order of work

`A safety → B measure → C speed → D owner spike → E owner page → F profile page`.
Each step ends with a check. Do not start the next one until it passes.
Coverage (G) runs alongside from C onward.

## A. Safety first

| # | Work | Done when |
|---|---|---|
| A1 | Check Lightsail snapshots. Add a nightly `pg_dump` copied off the server. | A dump restored into `lochin-testing` passes `tests/integration/postgres_constraints.sql`. |
| A2 | Back up the custody key store and master key separately from the database. | Restore tested. Deleted subjects stay deleted. |
| A3 | Add alerts for disk, memory, stopped ingestion and Telegram flood wait. | A test alert arrives. |
| A4 | Commit and release the collection gallery and migration 010. | CI and the production health checks pass. |
| A5 | Correct the server address in `ops/server-testing.md`, and state that the host runs production. | Reviewed. |
| A6 | Give the TON gift sweep a longer interval than its run time (about 1 h 45 min today, timer 30 min). | Visible idle time between runs. |

## B. Measure before changing

- Add `ops/bench_api.py`: a fixed set of requests (collection grid, collection
  page, filtered items, search with facets, item page), sequential and with 10
  users. Record p50, p95, p99 and errors.
- Run it on `lochin-testing` with a restored copy of production data, so
  production is not loaded.
- Save results under `docs/verification/`.
- Run `EXPLAIN (ANALYZE, BUFFERS)` on every request above the target.

Targets (project plan §4.2): filter search p95 ≤ 60 ms, item page p95 ≤ 25 ms,
server side.

## C. Speed

Do these one at a time and rerun B after each.

**C1. Bigger server.** At least 8 GB RAM and 2–4 CPUs. Snapshot, create the new
instance, move the tunnel, update `DEPLOY_HOST`, keep the old one until checked.
Then raise the PostgreSQL memory limit (now 512 MB) and `shared_buffers`.
This costs money every month and needs your approval.

**C2. Precomputed counts and floors.** New migration 011:

- `collection_stats(gift_id, currency, market, listed_items, floor_native, computed_at)`
- `facet_stats(gift_id, kind, attr_id, currency, items, listed_items, floor_native, computed_at)`

Rules: count distinct items, exclude stale listings from floors, keep exact
integer prices, never mix currencies, and return `computed_at`. Start with a
timed refresh job. Move to updates inside the projector only if the delay is
too long. Unfiltered pages read these tables. Combined filters still query
live rows. A test compares both results on the same data.

**C3. Cache.** Short (1–5 s) cache of popular queries, using the Redis that is
already running. Key includes the projector sequence or a short expiry.

**C4. Page size and loading.** Keep 24 items first, then load more. Do not ask
for facets until the user opens filters.

**C5. Events table.** Check how much is indexes and how much is data. Do not
delete events: history is a core feature. If size is the problem, partition by
month and later move old months to object storage, after a replay test.

**C6. Typesense.** Only if search still misses the target after C1–C4. The
adapter exists. ADR 0030 allows it as a stopgap. It needs its own memory. Build
no custom index before the benchmark gate.

**C7. Separate ingestion** onto its own server if it still slows the website.

## D. Owner spike (before any user interface)

One manual script with a capped number of requests. Gift lookups use a small
random sample of public gifts and only count the results. Profile and saved-gift
requests use only an allow-list of accounts that agreed (your own first).
Answer these:

| Question | Why it matters |
|---|---|
| How often does `getUniqueStarGift` return `owner_id`, only `owner_name`, only a wallet, or nothing? | Decides how often a profile link exists |
| Does the returned user work as input for `getSavedStarGifts` and `getFullUser`? | Without this there is no profile page |
| What does another user's profile return, and how many per page? | Sets cost per view |
| Are value fields (`value_amount`) present? | Decides how value is shown |
| Which flood waits appear? | Sets the request budget |

Save counts only, no identities. **Stop here if owners are rarely visible.**

## E. Owner on the gift page

**Design: fetch on click, keep in memory, store no profile.**

```text
browser → web (signed-in) → gateway → private socket → refresh worker → Telegram
```

- Extend `ops/telegram_refresh.py`. It already has one request at a time, a
  short queue and saved flood-wait parking.
- New route `POST /v1/items/{slug}/owner`, added to `api/openapi.json` in the
  same change.
- Typed answer with `state`: `available`, `name_only`, `wallet`, `hidden` or
  `unavailable`, plus `observed_at`. Unknown fields are rejected.
- Cache in worker memory for about 10 minutes. Nothing is written to the
  database, events or logs.
- The profile link uses a random short-lived token. Telegram IDs and access
  hashes never leave the worker.
- Opt-out list: store only a keyed hash of the peer ID. Check it before every
  answer.
- Limit lookups per signed-in user, so one person cannot use the whole budget.

Never read or return the original sender, recipient or message.

**Done when:** contract tests cover every state, opt-out, flood wait and
redaction; a test proves no identity reaches the database or logs.

## F. Profile page

- Route `GET /v1/profiles/{token}` and `GET /v1/profiles/{token}/gifts`
  (cursor paging).
- Shows display name, public username, bio, and the gifts the owner displays.
- Each gift shows the Telegram resale price if listed, and links to our gift
  page.
- **Value:** use Telegram's estimate when present, otherwise the collection
  floor. Label it "estimate", show how many gifts had no price, and keep
  currencies separate (there are no exchange rates yet).
- Photo: show initials at first. Showing Telegram photos means downloading and
  re-serving them, which the media rule does not allow until rights are
  resolved.
- Hidden gifts are not shown and not counted.

**Budget (estimate):** about 3 requests per uncached profile. At 1 request per
second that is at most about 20 new profiles per minute, and less while other
checks use the same session. D replaces this with a measured number.

**Release gate:** privacy policy updated and reviewed, opt-out working, off by
default behind a setting, tried with allow-listed users first.

## G. Coverage (alongside)

| Source | Use | Limit |
|---|---|---|
| Resale sweep | Listed gifts and price changes | Listed gifts only |
| TON data | On-chain owners and sales | On-chain gifts only |
| Gift views | Refresh what users actually open | Only visited gifts |
| Number sweep (1..issued) | Everything else | About 11.3M remaining, about 130 days at 1 request per second |

Publish real coverage per collection. Show missing data as unavailable.

Update 2027-01-01: step D was measured. Telegram gave no account id for any of
560 gifts, so the owner and profile pages in E and F cannot start from a gift.
See [project plan §6.9.1](../lochin-project-plan.md) and
[ADR 0044](decisions/0044-gift-ownership-and-profiles.md).

## Not in this plan

Searching people by name, history of a person's gifts, "who gifted whom",
collecting every owner in advance, extra Telegram accounts, a custom search
index, and animated gift artwork.

## Risks

| Risk | Handling |
|---|---|
| Profiles with gift values make owners targets for scams | Show only public data, keep no history, opt-out, require sign-in |
| Telegram restricts the account, which stops all Telegram data | Low fixed rate, respect flood waits, keep stored data usable without it |
| Privacy law or Telegram terms (API terms 1.1) | Legal review before public release |
| Owners mostly hidden | D is a stop point |

## Decisions needed from you

1. Pay for a bigger server? (C1)
2. Approve owner and profile display with the limits above? (D–F)
3. Who reviews the privacy policy? (F release gate)
4. Do the refresh worker and backfill use the same Telegram account? The
   project plan budgets one.
