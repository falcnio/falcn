# Phase 1 Round 4 Lane 3 — GET /v1/fx endpoint

Date: 2026-12-12. Branch: `phase1-round3` (in-tree, uncommitted, per lane
directive). Scope: light verification only — Go unit tests with fake
sources plus the real-HTTP Python contract suite; no DB cluster was run
(DB-backed test is env-gated and skipped locally, see below).

## Endpoint contract (plan §11.3 Meta group, §6.7, §11.4)

`GET /v1/fx` is a data route: it is registered on the mux like
`/v1/coverage` and gets **no** authorize exemption (only `/`,
`/health/live`, `/health/ready`, `/v1/schema` are exempt), so API-key
auth and rate limiting apply exactly as to items/names.

Request:

- `?currency=` — optional, repeatable and/or comma-separated
  (`?currency=GRAM,STARS`, `?currency=GRAM&currency=STARS`), at most 16
  raw tokens. Absent = every currency present in `fx_ticks`.
  Values canonicalize through `money.ParseCurrency`: case-insensitive,
  `TON` becomes `GRAM`, surrounding whitespace trimmed, duplicates
  de-duplicated.
- Unknown currency (not in the money registry, e.g. `EUR`), `USD`,
  empty tokens, >16 tokens, or any other query parameter → `400`
  `VALIDATION_FAILED` problem JSON. This follows the existing gateway
  precedent of rejecting unknown filter values rather than returning an
  empty list (`items.go` unknown market, `names.go` unknown state,
  search unknown currency). `USD` is in the money registry but is
  rejected because it needs no FX tick by definition
  (`money.NewFxRate` refuses it; migration 006 CHECKs
  `currency IN ('GRAM','STARS')`).
- No source wired (`Options.Fx == nil`), source error, or an invalid
  stored tick → `503` `SOURCE_UNAVAILABLE` problem JSON (with
  `Retry-After`, via the existing `problem` helper), mirroring the
  items/names no-DB pattern. Source error text is never leaked.

Response `200 application/json`:

```json
{
  "ticks": [
    {
      "currency": "GRAM",
      "usd_micro_per_major_unit": "2000000",
      "observed_at": "2026-12-12T11:59:30Z",
      "source": "fake-feed",
      "usd_stale": false
    }
  ],
  "generated_at": "2026-12-12T12:00:00Z"
}
```

- One tick per currency: the newest `observed_at` from `fx_ticks`
  (`SELECT DISTINCT ON (currency) ... ORDER BY currency ASC,
  observed_at DESC` in `DBFxSource.LatestTicks`, with the same
  defensive latest-selection in the handler for any `FxSource`).
  `ticks` is sorted by currency and is always present (empty array,
  never null, when no admissible tick exists).
- `usd_micro_per_major_unit` is integer USD micro-dollars per one
  major unit of the currency, as a **string** — exact integer money,
  never a float and never fabricated (AGENTS.md; `libs/money` FX
  semantics). Missing data is absent from the list, not zero-filled
  or labelled fresh.
- No ticks at all (source connected, table present) → `200` with
  `"ticks": []`, distinct from DB-down/source-down `503`.
- `generated_at` and the staleness computation share one read instant
  (`Options.Now()`), so the response is self-consistent.

### Staleness and future-tick semantics (§6.7 / §6.11)

- `usd_stale = (generated_at - observed_at) > money.FxFreshnessTTL`,
  importing the `libs/money` constant (5 minutes, §6.11 "freeze USD
  values after 5 min without a valid tick") — the literal is not
  duplicated. A tick exactly TTL old is still fresh (`age <= TTL`),
  matching `money.ConvertToUsdMicro`. §6.7's one-tick-per-second
  Gram/USD feed and versioned Stars/USD table are feed-side concerns:
  this endpoint only reads stored ticks and reports their age
  honestly; it does not aggregate feeds or call any live endpoint.
- Future-dated ticks: observed more than **60 s** after the read
  instant (`fxFutureSkew`, clock-drift tolerance) are **excluded from
  latest selection** — in SQL (`observed_at <= now + 60s` before
  `DISTINCT ON`, so an older admissible tick still wins) and again in
  the handler. Within-skew future ticks are shown with
  `usd_stale: false` (their age is negative). A currency whose only
  ticks are future-beyond-skew is simply absent (empty list → 200).

### OpenAPI (§11.3/§11.4)

`api/openapi.json` gains `GET /v1/fx` (200 `FxResponse` / 400 / 401 /
503 `Problem`, compact style mirroring `/v1/collections` etc.) and
`FxTick` / `FxResponse` schemas. No `securitySchemes` block was
invented: existing paths declare none; the operation `description`
notes the `X-API-Key` requirement in prose instead. HEAD works via
the mux `GET` pattern, as for sibling list endpoints.

## Files changed

- `services/api-gateway/fx.go` (new) — `FxTick`/`FxResponse` wire
  types, gateway `FxSource` interface
  (`LatestTicks(ctx, []money.Currency, now)`), handler `GET /v1/fx`,
  currency-param parsing, latest/future/stale selection.
- `services/api-gateway/fx_db.go` (new) — `DBFxSource` over
  `fx_ticks` (migration 006): `DISTINCT ON` latest-per-currency
  query, ≤16-currency bound, `money.NewFxRate` validation of stored
  rows (invalid row → error → handler 503).
- `services/api-gateway/server.go` — `Options.Fx FxSource` field,
  `GET /v1/fx` route registration, `/v1/fx` added to `isKnownPath`
  (so non-GET yields the standard 405). No authorize exemption.
- `services/api-gateway/fx_test.go` (new) — fake-source handler tests
  and the env-gated DB query test (below).
- `api/openapi.json` — `/v1/fx` path + `FxTick`/`FxResponse` schemas.
- `docs/verification/2026-12-12-phase1-fx-endpoint.md` — this file.

`cmd/gateway/main.go` was **not** edited (owned by Lane 5 this round).

## Integrator wiring (exact snippet for cmd/gateway)

Inside the existing `if pingErr == nil { ... }` block in
`services/api-gateway/cmd/gateway/main.go`, immediately after the
`NewDBNameSource` block, add exactly:

```go
				if fxSource, sourceErr := gateway.NewDBFxSource(db); sourceErr == nil {
					options.Fx = fxSource
				}
```

(Tabs as in the surrounding block.) Until this lands, the shipped
binary honestly returns 503 on `/v1/fx`; with it, `/v1/fx` serves
stored ticks whenever `LOCHIN_DATABASE_URL` is set and reachable,
like items/names. No other wiring is needed: route, auth and OpenAPI
are already in place.

## Test evidence

- `go vet ./services/api-gateway/...` — clean.
- `go test ./services/api-gateway/ -run 'TestFx|TestDBFx|TestFoundation|TestAuth|TestAPIKey' -count=1 -v` — PASS, including:
  - latest selection from unsorted fake rows (superseded and
    beyond-skew future rows lose), sorted output, `generated_at`;
  - staleness boundaries: exactly `FxFreshnessTTL` fresh,
    TTL+1s stale, future at exactly +60s selected, +61s excluded;
  - currency parsing: absent/comma/repeated/lowercase/`TON` alias/
    whitespace/duplicates; `EUR`, `USD`, empty token, empty value,
    17 tokens, unsupported param → 400 with the source never called;
  - no ticks → 200 `"ticks":[]`; nil source and failing source →
    503 `SOURCE_UNAVAILABLE` (no error text leaked, `Retry-After` set);
  - auth: deny-by-default 401 (source never called), missing/wrong
    key 401, valid key 200, `POST /v1/fx` → 405 `GET, HEAD`.
  - `TestDBFxSourceLatestPerCurrency` — **SKIP**:
    `LOCHIN_TEST_DATABASE_URL not set` (fx_test.go). The gated test
    seeds GRAM ticks at now−2h / now−10s / now+10m (future-excluded)
    and a STARS tick, asserts latest-per-currency and filtered
    reads, USD and >16 rejections, cleans up by
    `source='fx-endpoint-test'`, and skips pre-006 DBs via
    `to_regclass` — ready to run on the dedicated test database with
    migrations 001–006 applied. The SQL itself was not executed
    against a DB in this lane.
- `go test ./services/api-gateway/... -count=1` — ok
  (`services/api-gateway`, `services/api-gateway/cmd/gateway`).
- `go vet ./...` — clean at run time.
- Python (.venv): `openapi_spec_validator.validate` on
  `api/openapi.json` — OK. Contract suite
  `python -m unittest discover -s tests/contract -p test_api.py` —
  `Ran 4 tests ... OK` (includes the HEAD loop over every spec path,
  now including `/v1/fx`, and schema-embedded equality). Note the
  contract binary is built from `cmd/gateway` without the integrator
  snippet above, so there `/v1/fx` exercises the honest-503/HEAD
  path; the 200 path is covered by the Go handler tests.
- `go test ./... -count=1` — every package ok **except**
  `services/scheduler` (+cmd) failing to build
  (`ton_sale.go:277: Sale undefined`) from a concurrent lane's
  in-flight edit in the shared tree; unrelated to this lane
  (`services/api-gateway` ok in the same run).

## Limitations

- No live FX feed is claimed or contacted; ticks come only from
  stored `fx_ticks` rows written by the feed side (§6.7 aggregator
  remains a separate piece, cf. `money.FxSource`).
- DB query executed only in the gated test; it has not run against a
  real Postgres in this lane (no `LOCHIN_TEST_DATABASE_URL` locally).
- Endpoint is 503 in the built gateway until the integrator applies
  the 3-line `cmd/gateway` snippet above.
