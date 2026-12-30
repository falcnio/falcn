# Collection speed and source verification · 2026-12-30

## Evidence

At 07:12–07:13 UTC the [public test site](https://lochin.trqsh.uz/) returned
200 for the landing page. Four separate HTTPS requests from the workstation
took 0.807, 1.419, 0.734 and 0.772 seconds end to end. Median 0.790 seconds.
This includes connection setup and excludes browser rendering. The anonymous
collection route returned 307 to login three times. The [status page](https://lochin.trqsh.uz/status)
reported ready, search enabled, live ingestion disabled and coverage unavailable.
The [coverage page](https://lochin.trqsh.uz/coverage) also rendered an error
inside HTTP 200. The gateway source sets live ingestion to false unconditionally
and maps coverage capability to readiness. Check worker heartbeats and recent
projected observations before drawing conclusions about actual ingestion.

Two SSH attempts to the documented test host timed out on port 22 before
authentication. The documented key filename was absent at its recorded path.
No current database, process, query plan, authenticated browser or source
latency measurements. The [December 14 snapshot](2026-12-14-monitor-1h-status.md)
is historical. Fix the coverage read and inspect the pending-bundle conflicts
before using the stored listings as a benchmark reference.

The [Telegram trial](2026-12-05-telegram-campaign.md) measured 133 first pages
of 100 resale gifts at 994 ms median and 2,613 ms p95. A single session averaged
0.8865 starts/s across methods. The [12M Typesense benchmark](2026-12-12-typesense-12m.md)
measured 572 ms p95 for facets and 2,198 ms for cross-attribute top 50.
These are different workloads from a collection click. The current collection
route uses the database item list. Profile that path first.

## First implementation slice

1. Move catalog text and listed predicates before pagination. Search titles,
   IDs and observed prefixes across the catalog. Preserve exact case for
   identity. Rank globally with a deterministic tie-break and bind the cursor
   to the filter and ordering. Use a compact catalog projection for counts
   and native-currency floors, rebuilt from events. Count distinct listed
   items separately from venue listings.
2. Keep the collection header and attribute controls mounted. On a filter
   change update the URL, cancel superseded reads and request only the grid
   through the authenticated proxy. Accept a response only for the current
   request generation, including after back/forward navigation. Return the
   first 24 rows as a trial, with posters loaded separately. Compare with 60.
   Preserve keyboard focus and announce pending, empty and unavailable states.
3. Resolve exact attribute names to IDs within the collection. Test a query
   built from the active predicates against the existing nullable predicates
   using the indexes in migration 009. Select ordered IDs with a keyset limit
   before joining display fields and batching prices. Compare common, rare,
   empty and deep-page plans with EXPLAIN ANALYZE and BUFFERS on the test DB.
   Measure the existing query first. Avoid per-card reads.
4. Store the item page, relevant prices, observation times and projection
   sequence from one consistent read. The current list reads the sequence
   separately after the rows. Bypass the 60-second web cache for mutable
   data. Cache public projection fragments by collection revision and
   canonical query, including venue, currency, sort, cursor and access scope.
   Recalculate freshness at delivery. Keep private responses private.
5. Move the header's listing aggregates and the attribute endpoint's three
   count and three floor queries off the click path. Update affected buckets
   on listing changes and rebuild from events. When a floor disappears,
   select the next eligible price in that currency. Align stale exclusions
   across grid and floors. Report incomplete coverage separately.

## Fresh check on demand

For an explicit Telegram resale check, create an authenticated, rate-limited
refresh request with a documented OpenAPI contract. Return a job reference
immediately. Show the last observed matching page with its time and a checking
indicator. A strict freshness option can withhold rows until the check succeeds.

* Resolve the collection to its numeric gift ID and map selected attributes
  to verified Telegram IDs. Use OR within a kind and AND between kinds.
  Verify those semantics against real filtered results before enabling the
  mapping. Reject unsupported combinations explicitly. Use the official
  [resale method](https://core.telegram.org/method/payments.getResaleStarGifts)
  for the selected page. Match the requested number or price order. A price
  check must preserve native amounts and currency scope. Keep full sweeps
  in number order. The current Python adapter needs an explicit filtered mode.
* Coalesce identical requests by effective source parameters, including page
  and ordering. A new strict check needs an observation after the click.
  If an older request is already running, schedule one shared follow-up
  when needed. Prioritize visible pages within the existing account budget,
  enforce fairness across collections, honor flood waits and expire abandoned
  demand. Keep reconciliation capacity reserved.
* Sanitize before event emission. Use the existing typed event and projector
  path, retaining pending/final identity. Record a bounded verification receipt
  even when prices are unchanged. Wait for the committed sequence before
  notifying clients. Refetch the exact query once on completion, or deliver
  an equivalent versioned update. Discard late updates after filter changes.
* Label the scope precisely. A checked Telegram page verifies only that
  page. An absent slug can move between pages. Use full reconciliation or
  authoritative removal evidence for delistings. Never infer a collection
  floor from a filtered page. Distinguish checked zero matches, missing
  coverage, queued checks and unavailable sources. Other venues require
  their own authorized feeds. Unlisted gifts require separate evidence.

At the trial rate, even spending every call on five single-page collections
would average about 5.64 seconds per round. A 40% share yields about 14.1
seconds. These are capacity illustrations before retries and extra pages.
Measure queue time and checked-page age before promising a refresh interval.

## Acceptance

Measure authenticated click to first correct visible rows, click to verified
rows, upstream observation to visible change, and time to first poster
independently. Record p50, p95, p99, failures, queue depth and coverage.
Compare cold and warm paths, repeated and distinct filters, rapid navigation,
concurrent updates, unchanged prices, removals and source outages. Check
every sampled result against the same-sequence reference query. Run the
Phase 1 load gate of 50 requests/s and filter p95 ≤ 100 ms on the isolated
test setup. Track the later 60 ms server target separately.

Compare public competitor flows from the same region and device with the
same collection, venue, filters and sort. Use matched observations of the
same listing changes and report missed changes alongside latency. GiftSniper
publishes [5–10 second API data age on Pro](https://giftsniper.com/api/telegram-gifts-api?lang=en).
This is a vendor claim about data age. No comparable browser benchmark or
market ranking was established.

## Implementation checkpoint

The first slice uses a bounded request on a separate browser fetch, so the
grid can render while the Telegram check runs. There is no persistent job
queue. The gateway accepts at most 12 simultaneous checks with a 14-second
deadline. The worker shares identical queued requests, allows three distinct
queued requests and serializes source access. A fresh click after a read
starts requires another read. The response reports the first matching page
in number order. An unchanged listing is confirmed for that response only.
The displayed catalog retains gift-ID ordering. Precomputed aggregates and
the 50 requests/s benchmark remain outstanding.

The default gateway has no Telegram worker. The optional test overlay
`ops/compose.telegram-refresh.yaml` mounts only a private Unix socket
directory. Use the authorized host and isolated Compose project from
`ops/server-testing.md`. The gateway needs configured API keys and a
connected projection with a running projector. The worker needs an
exclusive, broker-sealed test session, separate from any running backfill.
Use the existing host-side credential environment and a dedicated external
directory owned by the worker, group 65532, mode 2750. Set
`LOCHIN_REFRESH_SOCKET_DIR` to that directory for the overlay. The worker
creates `worker.sock` with group access. Activate with
`LOCHIN_REFRESH_CONFIRM=1` and run `ops/telegram_refresh.py` using the
host virtual environment, `--socket` pointing to that socket and
`--envelope-path` pointing to the external sealed envelope. Never mount
the envelope directory into the gateway.

For real-data verification, check the projector checkpoint and worker
ownership first. Use an observed collection and its exact attribute names
from the gateway. Compare the saved page and the checked page for the
same filter and confirm prices and slugs against projected rows. Verify
that unrelated listings are untouched. Record separate click-to-grid
and click-to-checked times. Limit load tests to projected reads. Stop on a
flood wait and honor the persisted park. Run the rollback-only database
integrity suite and Linux race checks on the isolated test setup.

The Windows test results are in the progress log. The public test site
was reachable but repeated verified SSH attempts timed out before
authentication. No current server or live Telegram performance results
were obtained.

## Follow-up on the current server

The supplied Lightsail key and the pinned host key worked at the Falcn
repository's configured deployment address, 13.62.55.26. The previous
test address still timed out. The current server has two CPUs and 1.9 GiB
RAM. The running project is `falcn`. A separate `lochin-testing` Compose
project used PostgreSQL 16.16, networking disabled, and a private Unix
socket. The test gateway bound to 127.0.0.1:18080. No public traffic switch.

A read-only repeatable-read export copied public collection metadata
for 151 collections and selected attributes, items and active listings
for IntelligenceCup, HeartLocket, PreciousPeach, HeroicHelmet and MightyArm.
The sample contained 1,174 attributes, 1,593 items and 1,594 active listings
at checkpoint 6,144,406. Ownership and identity fields were excluded.
This is a partial read fixture. Counts outside those five collections have
no evidentiary value. Both test databases passed the rollback-only constraints.

Catalog search found MightyArm beyond page one. The exact Knockout,
Porrige and Jade Green filter returned MightyArm-5. The original database
confirmed the same 2,500,000,000,000 nanoGRAM and 116,973 STARS, observed
2026-12-29 13:16:27 UTC. The API marked the offer stale. With the worker
disabled the refresh route returned 503 SOURCE_UNAVAILABLE.

A first unpaced timing run hit HTTP 429. The repeat used 30 sequential
loopback requests per route with a 115 ms pause between starts of work.
The paired comparison alternated routes, used the same database, and
compared the SHA-256 of the sorted JSON for all 313 attribute entries.
The combined SQL query produced an identical payload.

| Route | Previous median / p95 ms | Combined query median / p95 ms |
|---|---:|---:|
| Attributes | 325.25 / 723.27 | 172.76 / 405.98 |
| Grid | 11.42 / 172.28 | 12.38 / 86.10 |
| Exact filter | 29.45 / 170.79 | 57.59 / 202.09 |

The runs were sequential on a busy shared machine. Only the attribute
query changed between builds. The variance on the other routes limits
attribution. The exact filter missed 100 ms at p95. These measurements
exclude browser rendering, Telegram and the 50 requests/s acceptance test.

## Live Telegram verification

The owner authorized pausing a backfill worker after its current bundle
finished. Shard 1 finished applying the bundle and entered its idle sleep.
The monitor paused its parent process only then, used its broker-backed
session for the test, and resumed it. The same process was active and
started a new run at 08:22:33 UTC. The other worker continued throughout.

The isolated `livecheck` database started with the real MightyArm catalog
and 313 attributes, with an empty event log. The authenticated loopback
gateway sent the exact model Knockout, pattern Porrige and backdrop
Jade Green request with a 24-item limit. Telegram returned one listing,
MightyArm-5, observed at 08:22:29 UTC on December 30. The refresh took
723.7 ms end to end from the test client to the gateway, worker, Telegram
and projection. The second price was 114,409 STARS, down 2,564 from the
stored observation. The first price remained 2,500 GRAM.

The test projector processed one item.minted and one listing.created,
with checkpoint 2 and zero quarantined events. The exact filtered GET
matched the returned slug and prices. The rollback-only checks passed
again on the populated test database. This is one successful live request
and a first-observation projection. It does not measure repeated refreshes,
price-change event handling, freshness across all listings, or browser
latency. No production gateway or web container was switched.
