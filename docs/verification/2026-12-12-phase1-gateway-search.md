# Phase 1 Lane 3 evidence (gateway search/auth fixes)

Scope: `services/api-gateway/**` and the search/status parts of
`api/openapi.json` only. Nothing committed.

## Semantics chosen

### Price sort (HIGH-4, plan §9.3/§9.4/§9.5)

§9.5 defines price sorting "per currency basis", §9.4 floors "in the
requested currency basis", and §9.3 sorts by `listing.price.usd`. No USD
basis (or FX) is projected yet, and fabricating one (or comparing STARS
minor units to GRAM nano-units) would be false data. Therefore:

- `listing.price.stars` / `listing.price.gram` select the basis by field.
- `price` / `listing.price_native` require exactly one currency, from
  `sort.currency` (`STARS`/`GRAM`, `TON` accepted as the GRAM alias used in
  `libs/money`) or from a single `listing.currency` eq/in filter reachable
  through AND clauses only. Ambiguous (multiple currencies, leaf under
  OR/NOT, or no selection) → 400 `VALIDATION_FAILED`.
- `listing.price_usd` / `listing.price.usd` → 400 (no USD basis projected).
- The DB layer enforces the same rule if called directly
  (`errSearchValidation`), takes `min(price_native)` only within the
  selected currency, and the search `total` applies the identical EXISTS
  filter as the page's `best.p IS NOT NULL`, so total and page population
  agree. New `listing.currency` leaf (eq/in/ne/not_in over STARS/GRAM).

### Cursor pagination (HIGH-3, plan §9.5)

`buildKeysetClause` emits a disjunction over the first differing key with
per-key operators (`>` ASC, `<` DESC). For
`ORDER BY price DESC, gift_id ASC, num ASC` this is
`p < $c OR (p = $c AND gift > $g) OR (p = $c AND gift = $g AND num > $n)`
instead of the old tuple `<` comparison, which skipped rows sharing the
cursor price. Same construction for num and default sorts.

### Auth (fail-open fix, plan §11.2)

No API keys configured → data routes (`/v1/*` data endpoints, `/metrics`)
deny with 401 `UNAUTHORIZED` unless `AllowInsecureNoAuth` is set explicitly
(`LOCHIN_ALLOW_INSECURE_NO_AUTH=1` in `cmd/gateway`, with a loud startup
`Warn` log from both `main` and `gateway.New`). Public routes remain
`/`, `/health/live`, `/health/ready`, `/v1/schema`.

**Ops implication (not silently exempted):** `/metrics` and `/v1/status`
require a key whenever keys are configured — and deny entirely when none
are. The shipped Prometheus template (scraping without credentials) will
therefore return 401 until the scrape config presents an `X-API-Key`
header (or the gateway is run with the dev opt-out, which must not happen
in production). Fixing the template is outside this lane's ownership
(`ops/`); it is called out here for the integrating lane. Likewise
`tests/contract/test_api.py` launches the binary with no env and expects
200 on `/v1/status`/`/metrics` and 503 on `/v1/items`: it passes when run
with `LOCHIN_ALLOW_INSECURE_NO_AUTH=1` (see evidence below) but a bare run
now gets 401s — that test needs the env (or a key) once the integrating
lane settles auth for the contract harness.

### Other fixes

- `market=` alone applies (independent EXISTS clause; `listed=false` plus
  a market is the conjunction and matches nothing).
- Coverage: one SQL aggregate (`count(DISTINCT CASE WHEN in-supply…)`
  left-joined per collection) inside the existing repeatable-read tx;
  `buildCoverageReport` mirrors `libs/coverage.Calculate` exactly
  (null denominators, null totals unless all complete, zero-issued ratio
  null, sort by ID). Response schema unchanged.
- N+1: `BatchGet` = 3 queries (items ANY + batched collection
  counts/floors + listings ANY) with aligned-null reassembly;
  `Collections` = 2 extra batched queries for the page; media:resolve
  uses a new optional `ExistingSlugs` batch method on the DB source
  (single ANY query) via an unexported optional interface in `media.go` —
  `ItemSource` itself is unchanged, and sources without the method keep
  the deduped per-slug `Item` fallback.
- Search snapshot: checkpoint + total + page + facets/floors in one
  repeatable-read read-only tx; `Lochin-Index-Seq` comes from the same
  snapshot (unexported `SearchResult.indexSeq`, wire schema unchanged).
- Bounds: pool `MaxOpenConns=25 MaxIdleConns=5 ConnMaxLifetime=5m
  ConnMaxIdleTime=5m` (constructors + `cmd/gateway`); 5s
  `context.WithTimeout` on item/search/name/collection/coverage/history
  DB paths.
- Readiness: `Ready()` (items + names) now also requires the
  `catalog-items` projection checkpoint row, not just a ping, so
  `features.search` cannot claim true with the schema absent.

## Evidence

- `go vet ./services/api-gateway/...` — clean.
- `go test ./services/api-gateway/ -count=1` — PASS (all non-DB tests).
  New: keyset clause exact-string tests (DESC/ASC/num), searchOrder
  cursor tests, currency derivation + resolve tests, market SQL shape
  test, coverage-vs-`libs/coverage` equivalence on 5 fixtures + duplicate
  and known>issued rejection, price-sort currency handler table (13
  cases), market-alone handler assertion, media batch-existence stub test
  (1 batch call, 0 Item calls), deny-by-default auth test (data 401,
  public 200, opt-out 200, keyed `/metrics`+`/v1/status` 401→200).
- Python contract: `LOCHIN_ALLOW_INSECURE_NO_AUTH=1 .\.venv\Scripts\python.exe
  -m unittest discover -s tests/contract -p "test_api.py" -v` — 4 tests OK
  (includes OpenAPI `validate()` of the edited spec). Caveat above: a bare
  run without the env now fails on 401s by design.

## DB-unverified

No `LOCHIN_TEST_DATABASE_URL` in this environment, so the DB-gated tests
were skipped locally (they compile and follow the existing seeded
patterns): `TestDBItemSourceReadsProjectedState`,
`TestDBcoverageSourceReadsProjectedState`, `TestDBNameSourceReadsProjectedState`,
and the new `TestDBItemSourcePriceSortPaginationAndMarketAlone` (equal-key
ASC/DESC price pagination across pages, STARS/GRAM total coherence,
market-alone, derived currency, batched BatchGet). The coverage SQL
aggregate, the repeatable-read search transaction, batched
counts/floors/listings queries, and checkpoint readiness therefore still
need one run against the disposable test database (see
`ops/server-testing.md`) before being claimed verified.
