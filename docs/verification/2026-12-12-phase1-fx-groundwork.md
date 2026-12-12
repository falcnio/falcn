# Phase 1 Lane 5 (continuation) evidence — FX groundwork

Scope: `libs/money/fx*.go` (new), `libs/projector/**` (USD population
only), `ops/postgres/006_fx_ticks.sql` (new),
`services/api-gateway/items_search.go` + `items_search_db.go` +
`api/openapi.json` (USD sort basis only), plus their accompanying tests
and this doc. Nothing committed. No live FX endpoint was called and no
public FX API is contacted by any test.

## Decisions (rate semantics, rounding, freshness)

### Rate unit: per major unit, exact integer math (plan §6.7, §7.3)

`fx_ticks.usd_micro_per_unit` and `money.FxRate.UsdMicroPerMajorUnit` are
integer USD micro-dollars (10^-6 USD) per **one major unit** of the tick
currency (1 GRAM, 1 STARS) — not per minor unit. Conversion
(`libs/money/fx.go:ConvertToUsdMicro`), with `Amount` minor units and
plan §7.3 provisional scales (GRAM 9, STARS 0, USD 6):

```
usd_micro = round_half_even(minor * rate / 10^scale)
```

Example: 1250 GRAM (`1250000000000` nano) at rate `1950000` ($1.95/GRAM)
→ `1250e9 * 1950000 / 1e9 = 2437500000` micro = $2437.50. All arithmetic
is `math/big`; no float anywhere. Rounding is **round-half-to-even** on
the exact remainder (2r vs d; ties go to the even neighbour), pinned by
tests at 0.5/1.5/2.5/3.5 micro and just beside ties.

Overflow/unavailable rules, all returning "unavailable" (NULL upstream),
never wrapping or truncating:

- result needs > 38 digits → unavailable (money layer, mirroring
  `Amount` and the `NUMERIC(38,0)` tick column);
- projector additionally requires the result to fit
  `listings.price_usd_micro BIGINT CHECK > 0` (migration 001):
  > int64 max or rounds to 0 → NULL.

USD→USD is the identity (amount returned as-is, `ok=true`, rate ignored,
even the zero `FxRate`), because no feed defines USD. Non-USD conversion
is unavailable when: amount uninitialized, rate currency ≠ amount
currency, rate zero/invalid/non-canonical/>38 digits, tick
future-dated vs the conversion instant, tick stale (below), or `asOf`
zero. `NewFxRate` rejects USD/unknown currencies, zero/negative/
fractional/padded/overlong rates, zero `observed_at`, and blank `source`;
the `TON` alias canonicalizes to `GRAM`.

### Freshness TTL: 5 minutes (deviation from the lane brief, with reason)

The brief suggested "e.g. 24h … if plan silent". The plan is **not**
silent: §6.7 sets Gram/USD at one tick per second (median of ≥2 feeds)
and §6.11 freezes USD values after **5 minutes** without a valid tick
(`usd_stale: true`). `money.FxFreshnessTTL = 5 * time.Minute` adopts that
bound — a tick exactly TTL old is still fresh, older is unavailable. With
a healthy 1s feed the bound never binds; it only rejects conversions from
a silent/sparse feed, where unavailable is the honest answer
(AGENTS.md). If the integrating lane prefers the brief's tentative 24h
provisional instead, it is a one-line const change (tests reference the
const, with boundary cases on both sides). Known consequence to revisit
with the live feed: a *versioned* Stars/USD table (§6.7) must be
re-observed as ticks at least every TTL, or Stars USD stays NULL.

### Projector population (event-time correctness)

On `listing.created` / `listing.price_changed` apply
(`libs/projector/fx.go`, wired in `projector.go`), the projector looks
up, **inside the apply transaction**, the newest `fx_ticks` row for the
listing currency with `observed_at <= event_time` (envelope event time —
never wall-clock `now`, so replay reproduces event-time USD per
§6.7/§7.3) and converts via `ConvertToUsdMicro` with that same instant
as `asOf`. No tick / stale / future / invalid / unstoreable → `NULL`
(the pre-FX behaviour). Interface: `projector.FxLookup` (tx-bound, so
the read shares the apply snapshot) with Postgres implementation
`DBFxLookup`; `New(db)` defaults to it, `NewWithFxLookup` allows
injection (used by the pure fake-lookup tests). Lookup errors other
than absence propagate into the existing transient/quarantine handling.

Deployment order is migrations first (runner applies 001–006). For a
database still at 001–005, `DBFxLookup` maps the missing-table error
alone (pq 42P01) to "no tick" so pre-006 deployments keep NULL behaviour
instead of quarantining every listing event; all other errors
propagate. Already-projected listings do **not** gain USD retroactively
— backfill would need re-projection of listing events with ticks
present (rebuild-lane concern, not this lane).

### Gateway USD sort basis (plan §9.3/§9.5)

Lane 3 rejected `listing.price_usd` because no USD basis existed; that
premise is now false, so the rejection was replaced (this is the
justification for updating those Lane 3 test expectations):

- `listing.price_usd`, `listing.price.usd` select the USD basis by
  field; `sort.currency: "USD"` (any case) selects it for
  `price`/`listing.price_native`; field/currency conflicts still 400.
  Unknown bases (e.g. `EUR`) still 400.
- Derivation is "likewise": field name and explicit `sort.currency`
  derive `SortCurrency="USD"`, exactly as stars/gram fields derive
  theirs. A `listing.currency` *filter* leaf still names native
  currencies only (`STARS`/`GRAM`/`TON`); `USD` there remains a
  validation error in both handler and DB layers, and
  `deriveSortCurrency` is unchanged (USD leaf → ambiguous).
- DB: USD basis = `min(price_usd_micro)` over active listings of **any**
  native currency with non-NULL USD; items with no USD price are
  excluded from page **and** total via the identical EXISTS filter,
  mirroring native-basis semantics. Keyset cursor reuses `best.p`
  (microdecimal string). No query-time conversion of native amounts.
- OpenAPI: only the two sort spots edited (search summary; `SearchRequest`
  sort description + `field`/`currency` enums).

Lane 3 tests updated to the new semantics: `items_test.go` (USD field /
dotted field / `currency:"USD"` / USD+USD → 200 `USD`; USD field +
STARS currency → 400; unknown-currency case now `EUR`),
`search_cursor_test.go` (`TestResolvePriceCurrency`: USD resolves to
(`"USD", 0, nil)`), and `items_db_test.go` gained a DB-gated USD
asc/desc/pagination + exclusion section inside the existing price-sort
test (projected USD values seeded by direct SQL update; population
itself is covered in `libs/projector`). Historical Lane 3 evidence
(`2026-12-12-phase1-gateway-search.md`) is left as written; this doc
supersedes its USD-rejection paragraph.

## Migration 006

`ops/postgres/006_fx_ticks.sql`: `BEGIN/COMMIT` in 004/005 style,
additive `fx_ticks(currency TEXT CHECK IN ('GRAM','STARS'),
usd_micro_per_unit NUMERIC(38,0) CHECK > 0, observed_at TIMESTAMPTZ,
source TEXT CHECK length>0, PRIMARY KEY(currency, observed_at))` plus
`fx_ticks_currency_observed_idx (currency, observed_at DESC)`, and the
`schema_migrations` row. Header comment defines the per-major-unit
semantics and conversion formula. Syntax-reviewed; **not executed
locally** (no Docker/psql/Postgres in this environment — see below).
Discovery needs no code change: `services/migrate.Discover` scans
`ops/postgres` by the `NNN_name.sql` regex (006 matches) with duplicate
numbers rejected. `ci.yml` has **no hardcoded version list** — the
`postgres-integration` job runs the runner with `-dir ops/postgres`
twice per package DB, so 006 applies automatically; no ci.yml change
needed from this lane. One stale comment for the integrating lane:
`ops/check-foundation.sh:41` says "Apply 001-005" (behaviour is already
whole-directory via the runner; only the comment is wrong).

## Live feed: missing pieces (by design)

Searched `tests/recorded/**` and `tests/contract/**`: there is **no
recorded FX rate fixture** (contract tests mention FX only to assert
values are *not* converted through an assumed rate). Therefore no
fixture parser was built and nothing calls a public FX API. What
ships instead:

- `money.FxSource` interface (`LatestRate(ctx, currency, asOf)`) — the
  feed-side contract, with **no implementation**;
- `DBFxLookup` (read side) + pure conversion + projector wiring.

Still missing before any live USD: endpoint/provider selection and
approval (§6.7 requires ≥2 independent Gram/USD feeds, median with >5%
outlier rejection; Stars/USD versioned table defaulting to Telegram's
published rates, itself ⚠️-marked "confirm" in the plan); tick writer
service/scheduler cadence (1s Gram ticks ⇒ upsert/append policy for
`fx_ticks`, retention); live-listing recomputation every 10s / >0.1%
rate move (§6.7) and `usd_stale` surfacing (§6.11) — note the
price_usd_micro column holds the event-time value and nothing here
refreshes it live; GRAM scale confirmation (provisional 9 decimals,
Spike B); the §11.2 `/v1/fx` endpoint (plan line 1334) is not built.

## Verification (this environment, 2026-12-12)

- `gofmt -l libs/money libs/projector services/api-gateway` — clean.
- `go vet ./...` — clean (final run; transient mid-run breakage in the
  concurrent `services/projector` lane's `rebuild.go` was observed and
  resolved by that lane before the final run).
- `go test ./libs/money/... ./libs/projector/... ./services/api-gateway/... ./services/migrate/...`
  — PASS. New: money conversion exact/alias/zero cases, half-even
  rounding table, USD identity, stale/future/boundary/invalid/mismatch
  unavailability, 38-digit overflow boundaries (incl. GRAM max at $1
  vs $2), `NewFxRate` validation table; projector fake-lookup table
  (event-time instant asserted, stale/future/zero/int64-overflow/
  38-digit → NULL, error propagation, invalid price quarantine class);
  gateway USD handler cases + resolve/derive tests.
- `go test ./...` — PASS (all packages, final run).
- Python: `python -m unittest discover -s tests/contract -p test_api.py`
  — 4 tests OK (includes OpenAPI `validate()` of the edited spec).
- `api/openapi.json` parses (20 paths).

### DB-unverified (skipped locally, must run in CI)

No `LOCHIN_TEST_DATABASE_URL`, Docker, or psql in this environment, so
DB-gated tests compiled but skipped: `TestProjectorListingFXPopulation`
(newest-pre-event-tick wins, no-tick NULL, past-TTL price change clears
USD to NULL; self-skips if `fx_ticks` is absent) and the new USD section
of `TestDBItemSourcePriceSortPaginationAndMarketAlone`, plus all
pre-existing DB-gated tests in those packages. Both packages are
already in the CI `postgres-integration` job list (`ci.yml:118`), which
migrates a disposable DB with the runner (001–006) per package — that
run is the execution proof for migration 006 and the two tests above;
it has not happened yet and is not claimed here.
