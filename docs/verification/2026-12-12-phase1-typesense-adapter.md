# Phase 1 Typesense search adapter (ADR 0030 stopgap) — 2026-12-12

Lane 5 of Phase 1 Round 3. Built the Typesense-backed `Search` adapter
behind the existing gateway `ItemSource`/`SearchSource` interfaces, per
plan §5.5/§9.6 (MVP Typesense adapter) and ADR 0030. **No production custom
index was built** (the §5.5 gate is untouched; ADR 0030 stands), no live
Typesense server was contacted (owner directive: unit tests with httptest
fakes only), and `api/openapi.json` is unchanged because wire/error
semantics are preserved (see below).

## Files changed

| File | Change |
|---|---|
| `services/api-gateway/typesense_client.go` (new) | Bounded Typesense HTTP client: config validation, per-client transport, typed errors, single-collection GET search + ping. |
| `services/api-gateway/typesense_adapter.go` (new) | `TypesenseItemSource`: composition over the wrapped DB source; Search translation; hydration; facet mapping. |
| `services/api-gateway/typesense_test.go` (new) | httptest-fake Typesense tests: translation table, hydration, error kinds, delegation/Ready, handler-level semantics. |
| `services/api-gateway/cmd/gateway/main.go` | Backend-selection wiring only (env parsing helpers + startup gate). DB pool/timeout settings untouched. |
| `services/api-gateway/cmd/gateway/main_test.go` (new) | Backend-selection config tests (injected getenv/readFile, no DB). |
| `docs/verification/2026-12-12-phase1-typesense-adapter.md` | This evidence. |

Not edited: `items_search*.go`, `server.go`, `libs/*`, projector, compose,
shared docs. Uncommitted, on branch `phase1-live-wiring`.

## Client (`typesense_client.go`)

- Endpoint: `GET /collections/{collection}/documents/search`, the shape
  evidenced by Q1–Q4 in `ops/bench_typesense.py` (`q=*`, `query_by=slug`,
  `filter_by`, `facet_by`, `per_page`, `max_facet_values`, `sort_by`).
  `multi_search`/POST search are not used (never exercised by the bench
  evidence). Ping: `GET /collections/{collection}` (the bench harness's
  post-import info call). No `/health` assumption.
- Response decode: `found`, `hits[].document`, `facet_counts[]` (named in
  the adapter task; `grouped_hits` is deliberately not decoded — floors,
  below). A missing/negative `found` is a decode error, never a silent 0.
- Transport (per-client, built unless a test injects its own): no env
  proxy, TLS ≥1.2 with system roots, 2 s dial/handshake bounds, ≤10 idle
  conns/host, `http.Client.Timeout` = config timeout (default 5 s, mirroring
  the gateway DB `queryTimeout`), **no redirect following** (3xx surfaces as
  a typed HTTP-status error; a credential-bearing header is never replayed
  to a redirect target), response body capped at 1 MiB.
- API key: caller-supplied only (cmd/gateway reads the file named by
  `LOCHIN_TYPESENSE_API_KEY_FILE`); sent solely as `X-TYPESENSE-API-KEY`;
  never logged, never in error strings (asserted in tests). Base URL with
  userinfo/query/fragment is rejected at construction.
- No retries (bench retries idempotent calls; the gateway deliberately
  makes one bounded attempt and maps failure to the existing 503).
- Typed errors (`*TypesenseError`, kinds `unavailable` / `timeout` /
  `http_status`+status code / `decode`). HTTP status is preserved as
  class+code without body content. 429 and 5xx therefore reach the handler
  as the existing `503 SOURCE_UNAVAILABLE`; a Typesense 400 (schema/config
  mismatch on the deployed collection) is also 503-held, not mislabeled as
  client validation. All adapter rejections of *client* constructs return
  the existing `errSearchValidation` (400 `VALIDATION_FAILED`).

## Assumed index document schema (assumptions, unverified live)

No indexer/projector for a production Typesense collection exists in this
lane's ownership, so the adapter defines this contract, derived from the
bench schema (Q1–Q4 field names) and documented here as assumptions to
verify against the deployed collection before enabling the backend:

- `slug` (string, required — the only hit field the adapter decodes),
  `collection`, `num`, `model`, `pattern`, `backdrop`, `listed`,
  `price_usd_micro` (optional, sortable; best listing's projected USD price).
- `collection` must be int64 gift_id. The bench schema used int32 on
  synthetic ids; real projected gift_ids (fixture `5000000000000000001`)
  exceed int32.
- Multi-field `sort_by` (`field:asc,collection:asc,...`) mirrors DB
  tiebreaks. Only single-field `sort_by` is directly bench-evidenced.
- Integer bracket lists (`collection:[1,2]`, `num:[5,2]`): bracket syntax is
  bench-evidenced for strings (Q2 `model:[Model01,Model02]`).
- String values containing spaces are backtick-quoted; the bench harness
  evidences no escaping rule, so values containing filter-syntax characters
  (`,[](){}<>=!:;&|*"'\``, backslash, controls, edge whitespace) are
  **rejected** (400), never escaped or interpolated.
- An absent optional `price_usd_micro` fails the adapter's `>=0` filter
  (used to mirror the DB USD-sort population exclusion).
- Facet values for integer fields may be JSON numbers or strings; the
  decoder tolerates both (`collection` values are handled numerically).

## Translation coverage matrix

Supported translations are exact against semantics; anything not listed is
rejected with `errSearchValidation` (400) **before any Typesense call**
(asserted in tests), never approximated.

### Structure

| Construct | Backend behavior |
|---|---|
| nil `where` | Browse-all (`q=*`, no `filter_by`). |
| Leaf; AND (flattened, nested AND ok) | ` && `-joined clauses, bench Q2 shape. Leaf count >64 rejected (mirrors §9.3 handler limit). |
| OR of `eq`/`in` leaves on one field | Merged to a single IN clause (exactly equivalent). Merged clauses are exempt from facet-field exclusion (DB excludes only direct AND leaves). |
| OR mixed fields / non-leaf children; NOT (any) | Rejected. |
| Cursor present (`SearchQuery.Cursor != nil`) | **Rejected.** Typesense paging in the evidenced shapes is offset/page-based (`per_page`); there is no keyset equivalence, and offset-as-keyset masquerading is prohibited. Consequence: `NextCursor` is always null on this backend — search returns the first page only. |
| Limit outside 1..200 (direct calls) | Rejected (handler already guarantees this range). |

### Leaves (field × op)

| Field | Supported | Rejected |
|---|---|---|
| `collection` | `eq`, `in` — each value resolved through the wrapped source's `Collection` (same identifier forms and `ErrNotFound`→404 as DB) to decimal gift_id: `collection:=N` / `collection:[…]`. | `ne`, `not_in`, `gte`, `lte`, `between`, `exists` (DB's `ne`/`not_in` NOT-ANY and its ANY-fallback for other ops are not mirrored). |
| `model`, `pattern`, `backdrop` | `eq` → `field:=v`; `in` → `field:[…]` (deduped). | `ne`, `not_in`, `gte`, `lte`, `between`, `exists`. (Note: the §9.3 example `backdrop not_in` therefore 400s on this backend.) |
| `listed` | `eq` → `listed:=true/false`; `ne` → flipped `:=` (exact on a total bool field, DB flips its EXISTS predicate the same way). | `in`, `not_in`, `exists`, ranges. |
| `num` | `eq`, `in`, `gte`, `lte`, `between` (as `>=lo && <=hi`, Q2 range shape). Values must fit uint32. | `ne`, `not_in`, `exists`. |
| `market`, `listing.currency`, `listing.price_native` | — (all rejected) | DB clauses are EXISTS-over-*any*-listing predicates; the evidenced document carries no fields that can express them exactly. `market` is listed in the bench schema with no bench query filtering/faceting by it. This is deliberately stricter than §9.6's "best-listing-only venue filter" MVP note: that noted limit would change the result population, so this adapter rejects instead (see Limits). |
| unknown field / bad value counts | — | Rejected, mirroring DB validation errors (including cases where DB would index `Values[0]`). |

### Sorts (single key, as the handler produces)

| Sort | Translation |
|---|---|
| default (`""`) | `sort_by=collection:asc,num:asc` (DB `gift_id ASC, num ASC`). |
| `num` asc/desc | `num:{asc\|desc},collection:asc`. |
| `price` + USD basis (explicit or derived) | `sort_by=price_usd_micro:{asc\|desc},collection:asc,num:asc`, plus `price_usd_micro:>=0` filter so page **and** `Total` exclude items with no USD price, mirroring DB (`best.p IS NOT NULL`). |
| `price` + STARS/GRAM basis; basis missing/ambiguous | Rejected — no bench-evidenced sortable native-price field exists (only `price_usd_micro`); native amounts are never converted at query time (round-2 USD-basis rule preserved). |
| unknown sort field | Rejected. |

### Facets

- Fields: `model`, `pattern`, `backdrop`, `collection` (limit 1..200).
  `market` facet rejected (same population mismatch as the leaf).
- Disjunctive semantics preserved the DB way: **one extra Typesense search
  per requested facet** (`facet_by=<field>`, `per_page=0`,
  `max_facet_values=<limit>` — the bench Q1 facet-browse shape) whose filter
  excludes direct AND leaves on that field. Total Typesense calls per
  search: `1 + len(facets)` (+ hydration below), sequential.
- Price-sort population exclusion is *not* applied to facet candidate sets,
  mirroring DB `facet()` (whose candidates are the where clause only) —
  tested explicitly.
- Values/counts map from `facet_counts` in server-returned order, truncated
  to the requested limit. `collection` values (decimal gift_ids) are mapped
  to public collection ids via the wrapped source (bounded: ≤ limit calls);
  unresolvable numeric values fall back to the DB COALESCE shape
  `gift-<id>`.
- **Floors are always empty** (`"floors":[]`, non-nil). The evidenced
  shapes carry no per-value native-currency listing price/market, and a
  `ListingFloor` (exact native money) must never be derived from
  `price_usd_micro`. This diverges from the DB path, which returns floors;
  it is documented here rather than silently fabricated. The bench Q1
  `group_by` floors shape is not adopted (it would still lack native
  price/market fields for `ListingFloor`). Precomputed-floor fallback
  (§9.6) is projector/ClickHouse work outside this lane.

## Hydration & totals

- `Total` = Typesense `found` from the main search (with the USD
  `>=0` clause when USD-sorted, above).
- Page items: hit slugs (hit order) → **one** wrapped `BatchGet` call
  (bounded by the page limit, ≤200 slugs; DB BatchGet is 3 queries) →
  `ItemSummary{Slug, ID(item_id), Num, GiftID, Model, Pattern, Backdrop}`
  from `ItemDetail`, identical to the DB search summary shape. Hit order is
  preserved regardless of BatchGet entry order (tested).
- A hit whose slug is no longer projected (stale index) is skipped — the
  page may be short while `Total` still reports the index count. No summary
  fields are taken from the index document except `slug`, so nothing is
  fabricated from potentially stale Typesense copies. A hit without `slug`
  is a typed decode error (503).
- `Lochin-Index-Seq`: the adapter leaves `indexSeq` nil, so the handler
  falls back to the wrapped DB checkpoint. That header describes the
  Postgres projection, **not** the Typesense contents (which may lag or
  lead it); acceptable only as a documented stopgap limitation.
- Every other `ItemSource`/`ExtraSource` method delegates untouched to the
  wrapped source (composition). `Ready` = wrapped `Ready` **and** Typesense
  ping.

## Config / env contract (`cmd/gateway`)

| Env | Meaning |
|---|---|
| `LOCHIN_SEARCH_BACKEND` | unset/empty/`postgres` (default) → DB search. `typesense` → wrap DB source with the adapter. Anything else: startup exit(1). |
| `LOCHIN_TYPESENSE_URL` | required iff typesense (http/https, no userinfo/query/fragment; path prefix allowed). |
| `LOCHIN_TYPESENSE_API_KEY_FILE` | required iff typesense; external file, contents trimmed; never a flag/plain env value, never logged. Missing/unreadable/empty: startup exit(1). |
| `LOCHIN_TYPESENSE_COLLECTION` | optional, default `items`. |

Startup behavior mirrors the existing DB ping gate's shape but splits the
cases honestly: **misconfiguration** (unknown backend, missing URL/key
file, invalid client config, or typesense selected with no DB item source
to wrap) logs Error and exits 1 before serving; **unreachable at startup**
(2 s ping) logs Error, still wires the adapter (search then returns honest
503s, `Ready`/status reflect it, all other routes keep serving from the DB
projection). Pool settings (25/5, 5 min lifetimes) are untouched.

`/v1/status`: no `server.go` edit was made (not owned here). The existing
`features.search` already reads `ItemSource.Ready`, so with this adapter it
reflects DB **and** Typesense reachability with no change. A backend-name
field would require editing `server.go` and was skipped per lane ownership.

## Verification (no live Typesense; httptest fakes only)

```text
go vet ./services/api-gateway/...                       PASS
go test ./services/api-gateway/ -count=1                PASS (incl. existing suites)
go test ./services/api-gateway/cmd/gateway/ -count=1    PASS
go test ./... -count=1                                  PASS (all packages, at run time;
                                                         concurrent lanes share this tree)
```

New coverage: client config validation; full translation table (every row
above, incl. "no Typesense call on rejection"); translation+hydration
end-to-end over the fake (exact `filter_by`/`sort_by`/`per_page`/
`facet_by`/`max_facet_values`, API-key header, hit-order hydration,
disjunctive facet filter); stale-index skip; collection-facet resolution;
merged-OR/price-clause facet exclusion nuances; error kinds (429, 500,
timeout via 50 ms client bound, decode ×3, unavailable, redirect-not-
followed with the key-leak assertion); delegation + `Ready` both ways;
handler-level 200/400/503 semantics incl. cursor rejection with a real
DB-format cursor; cmd/gateway env parsing (defaults, trimming, missing
URL/key-file/unreadable/empty failures).

## Honest limits vs §9.6 (unchanged gate)

- This is the §9.6 **MVP stopgap adapter**, not the Hot Index. It implements
  `Search` translation/hydration only — no mutations, checkpoints, epochs,
  or index maintenance (no indexer exists in this lane).
- The 12M gate evidence is unchanged and still breached
  (`docs/verification/2026-12-12-typesense-12m.md`: Q1 facet browse p99
  612.5 ms, floors `group_by` p99 2075.3 ms, Q2 p99 2299.3 ms sequential;
  20-worker probe OOM-killed the container, 0/1000 completions). Nothing
  here measures or improves those numbers; the Hot Index remains required
  target work (Phase 3 per ADR 0030), and p95 ≤60 ms / 2,000-rps
  certification remains open on sized hardware.
- First-page-only search (cursor rejection, `next_cursor` always null) is
  a real capability regression vs the DB backend while typesense is
  selected; operators must not select it expecting keyset paging.
- Facet floors empty (above); market/currency/`price_native` filters and
  `ne`/`not_in` on string/num fields rejected (above) — the supported
  subset is intentionally narrow/broad-browse shaped (Q1/Q2-like), which
  is the ADR 0030 restriction ("narrow single-collection browse").
- Assumptions listed under "Assumed index document schema" (notably
  multi-field `sort_by`, integer bracket lists, backtick-quoted spaced
  values, absent-optional-field filter behavior, and the production
  collection schema itself) are unverified against a live server per the
  no-heavy-runs directive; a mismatch surfaces as typed 503s, not silently
  wrong results, but must be confirmed on the test server before any real
  deployment selects this backend.
