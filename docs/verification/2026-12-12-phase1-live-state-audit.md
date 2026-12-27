# Independent Phase 1 server-state audit — 2026-12-12

Audit window: 18:21–18:29 UTC (23:21–23:29 Asia/Tashkent).
Requested after a separate AI reported ranks 36–50 complete. Requirements
reread: plan §§6.2.3, 6.9–6.11, 8, 13, 18, 19.1 and 20.1–20.2.

## Scope and provenance

- Connected to the authorized Ubuntu test server using the external PEM,
  pinned known-host verification and the Git OpenSSH hybrid KEX options in
  `ops/server-testing.md`. Used Compose project `lochin-testing`.
- Inspected public-fact aggregate SQL in repeatable-read, read-only
  transactions; gateway/web loopback HTTP; process/container names; source
  code and selected source hashes. Ran offline tests and the existing
  rollback-only database integrity script. No live Telegram/TON/FX calls,
  account logins, backfill, service restart, migration or data repair.
- Local checkout is clean `web-app-v0` at `c7fb682` before these audit docs.
  The server source directory is an extracted tree without `.git`, so an
  exact whole-tree deployed revision is unavailable.
- Server Telegram adapter git blob is
  `ce922bb2b807b596afcc4f03d3cf493f6afa6c99`, matching open PR #31,
  `fix/resale-dual-currency` (head `a3c480d12e701383bbc647dd073d0b035b9f0ade`).
  Its SHA-256 is
  `568a06dd73e613db1b10f53e258e3b8c6d01cec6b10d26a9b614f29473f3a983`.
  Server scheduler main and gateway server hashes match the local checkout.
  Local tests alone therefore do not establish server Python compatibility.
- No private identities, sessions, credentials or environment values were
  printed. Runtime configuration inspection emitted only auth booleans and
  the backend name. A forbidden-key-name scan of event payloads returned
  zero matches; this narrow scan is not a full privacy certification.

## Verified current counts

Same counts observed at 18:22 and 18:28 UTC:

| Metric | Observed |
|---|---:|
| Catalog collections | 151 |
| Events / maximum event sequence / event sequence allocator | 25,018 |
| Projector checkpoint (`catalog-items`, v1, `all`) | 25,018 |
| Items | 11,067 |
| Active listings, Telegram / STARS | 10,763 |
| Collections with items / at least 200 items | 50 / 50 |
| Collections without items | 101 |
| Chill Flame items | 1,267 |
| Each of the other 49 populated collections | 200 |
| Collections with known `issued` / `total` / TON parent | 0 / 0 / 0 |
| Collections with an observed slug prefix | 50 |
| Quarantined events | 0 |
| FX ticks | 0 |

The user's current 25,018 / 11,067 / 10,763 / 25,018 figures are confirmed.
The reported historical baseline was not independently observed; its
arithmetic delta is +6,000 events and +3,000 items/listings. Account split
8/7, upstream zero-error/flood-wait claims, rank order and the rank-50
resale-availability cutoff cannot be independently certified from these
database aggregates. No account identifiers were collected to do so.

Event catalog at this cut:

- `catalog.collection_added`: 151.
- `item.minted`: 11,067 (10,934 operator-assumed `upgrade`, 133 observed
  `craft`; these seed item state, not proven historical mint timestamps).
- `listing.created`: 13,800.
- No supply-change, listing-price-change/removal, owner-transfer, sale,
  offer, auction or name-state events are present.
- All event sources/finalities are `telegram` / `final`. `minted_at` is
  null on all items; do not reinterpret capture times as actual mint times.

## Data correctness findings

### 1. A checkpoint at the tail does not prove every listing was projected

Reconciled the latest `listing.created` per `(slug, market)` against
current items and active listings. This is a comparison to the last
retained observation, not a claim about current Telegram prices:

| Latest listing observation outcome | Count |
|---|---:|
| Distinct latest `(slug, market)` observations | 11,824 |
| Item still missing from current state | 757 |
| Item exists but listing missing from projection | 304 |
| Listing exists but projection source sequence is older | 342 |
| Projected price differs from latest observed price | 337 |
| Projected currency differs | 0 |

All missing-item/missing-listing observations belong to Chill Flame.
Its 1,267 current items have only 963 active listings. Older projection
source sequences are not themselves proof of a different price; the
separate price comparison above establishes 337 differences.

Cause visible in `libs/projector/projector.go`:

- `applyListingCreated` returns `outcomeUnknownItem` when the item has not
  arrived. This advances the checkpoint without quarantining the event.
  Later item insertion does not retry that listing automatically.
- For an existing active `(item_id, market)`, a further `listing.created`
  uses `ON CONFLICT ... DO NOTHING`. Repeated fresh dumps ingested as
  creates cannot substitute for a state-aware diff emitting
  `listing.price_changed`.

All 10,763 stored listing source-event IDs resolve, their stored last
sequences match those referenced events, and their prices match those
referenced payloads. That internal consistency does not resolve the
newer-observation mismatches above. Fix/retry the ingestion/projection
ordering and diff semantics before calling reconciliation complete.

### 2. Freshness is not implemented across the serving path

At 18:23 UTC all 10,763 listings were older than five minutes; 5,763 were
older than one hour. All had `is_stale=false`. Plan §13.1 targets Telegram
listing changes at 15 seconds, and §13.5 classifies age beyond 5× target
as stale. Item/listing HTTP responses have no `freshness` object; listing
responses expose neither the stale flag nor the confirmation watermark.
Collection floors use active listing rows without exposing this staleness.

The sample item had `checked_at=2026-12-12T17:40:33Z` at a request around
18:24 UTC. `/v1/coverage` returned index sequence 25,018 and lag 317,697 ms.
Readiness `200` proves the projection is readable, not current upstream data.

### 3. Supply facts are captured but do not reach the projection

`Adapter.sanitize_gift` retains `availability_issued` and
`availability_total` in the sanitized detail wire. `normalize_gift`
validates them, then omits them from its observation DTO. The replay path
seeds catalog/item events without `catalog.supply_changed`; all projected
denominators remain null. Add a typed, observed supply path with provenance
and ordering validation. Do not infer issued counts from sampled item
counts, maximum item numbers or catalog `availability_remains`.

`GET /v1/coverage` correctly returns 151 collections with null totals for
issued/known/ratio/gap. Fifty collections with 200-item resale samples do
not establish 100% coverage for any collection or the top-five MVP gate.

### 4. Partial replay dumps lose source-completeness metadata

Server `ops/dump_resale_pages.py` stops at `max_pages` and saves a bare
array, dropping the upstream `has_more` / `next_offset` and bound status.
`ReplaySource.ResalePage` interprets the end of that array as source
exhaustion. `resalepoll.Sweep` then permits removal events for previous
listings missing from a truncated dump.

Reproduced offline with the actual exported Go implementations and the
existing three-listing synthetic fixture. Supplied a one-row truncated
array with all three listings as prior state:

```json
{"complete":true,"dump_rows":1,"events":{"listing.removed":2},"previous":3}
```

The probe ran in memory with no database sink; the temporary Go source was
removed. This proves a possible false-removal path; the current database
has no removal events, so no such live deletion is claimed. Preserve the
capture envelope/completeness in replay before using bounded captures for
reconciliation or continuous loops.

## Runtime and HTTP observations

- Gateway, PostgreSQL, Redis, Typesense, ClickHouse, Redpanda, custody
  broker, web and tunnel containers are running. Published service ports
  are loopback-bound. No scheduler/projector/FX/Python ingest process was
  running at the observation time; there are no corresponding continuous
  worker containers in `docker ps`.
- `/v1/status`: status `ok`, mode `foundation`, coverage/search true,
  `live_ingestion=false`, `media_mirroring=false`.
- Gateway uses the PostgreSQL default search backend. Runtime auth flags:
  development no-auth true, API keys configured false. Public alpha auth
  and quotas still need completion; no secrets were printed or changed.
- Real HTTP: health live/ready, status, coverage, collections (all 151),
  items, second cursor page (three rows, no overlap), item detail/history/
  media and a faceted search all returned 200.
- Search returned total 11,067, five items and one requested facet. One
  request took about 100 ms. This is functionality evidence only, not
  50-rps p95 or any other performance certification.
- Username and number reads return empty lists. `/v1/fx` returns an empty
  tick list; all listing USD values are null.
- Loopback web home, coverage, Chill Flame collection and a sample item
  returned 200. No browser interaction/accessibility/animation or web
  performance acceptance was rerun. Previously identified static risks
  remain: ItemGrid effect cancellation, authenticated browser pagination,
  and home catalog limited to 50 without pagination.
- The existing scheduler `-loop` does not implement live Telegram reads:
  its Telegram mode is replay, the source is loaded before the loop, and
  `telegram-live` is refused. Running the loop on the same dump will not
  refresh Telegram. A live source bridge plus persisted scheduling state,
  proper rate budgets, diff and cancellation handling must be wired first.

## Verification actually executed

On the authorized Linux server tree, with `LOCHIN_TEST_DATABASE_URL` unset:

| Check | Result |
|---|---|
| `go vet ./...` | exit 0 |
| `go test -race -count=1 ./...` | exit 0, all packages |
| `.venv/bin/python -m unittest discover -s tests/contract -v` | 264 tests, one failure, exit 1 |
| Dedicated DB `tests/integration/postgres_constraints.sql` | `BEGIN`, `DO`, `ROLLBACK`, exit 0 |

Python failure reproduced on server:

```text
test_resale_listing_extraction_stars_and_ton_fail_closed
(test_telegram_adapter.TelegramAdapterTests), amounts='StarsAmount'
tests/contract/test_telegram_adapter.py:155
AssertionError: AdapterError not raised
```

The contract suite includes the real HTTP/OpenAPI checks. Its one failure
matches open PR #31's failed Ubuntu CI. PR #32's CI is green. DB-gated Go
integration tests skip in this invocation; their prior CI results and the
rollback-only integrity check are distinct evidence. No load/soak trial,
live compatibility trial or production SLO is certified by these tests.
Server-side transient test logs are under `/tmp/lochin-audit-20261212-*`.

One initial listing-reconciliation SELECT used an unnecessarily expensive
correlated query. Only that audit query and its parallel worker were
cancelled, then replaced with bounded, materialized aggregate queries
with a five-second statement timeout; the results above are from those
successful queries. No application job or data transaction was cancelled.

## Next work in plan order

1. Resolve the dual-currency code/test contract and integrate PRs #31/#32
   with an identifiable, tested server source revision.
2. Repair/reconcile unresolved listing events and latest-price projection;
   preserve partial-capture semantics so bounded samples cannot fabricate
   removals. Keep original events and applied migrations intact.
3. Add serving freshness/stale handling, then wire actual live Telegram
   refresh through scheduler → eventstore → projector. Certify bounded
   continuous operation; looping a replay file is insufficient.
4. Project observed supply facts, then measure top-five full coverage and
   top-20 item completeness per the Phase 1 scope. Ranks 51–151 at 100/200
   rows each add catalog breadth but do not replace these gates.
5. Complete Phase 1 search/load/onboarding acceptance. Memory snapshots/
   time travel, production Hot Index, TON event integration, FX feeds,
   media rights/pipeline, partners/realtime and Phase 4 hardening remain
   as already tracked. No Phase 1 exit or production deployment is claimed.
