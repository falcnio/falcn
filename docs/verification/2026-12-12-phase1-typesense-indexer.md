# Phase 1 Typesense stopgap indexer — 2026-12-12

Lane 4 of Phase 1 Round 4. Built `services/typesense-indexer`: a bounded
backfill indexer that feeds the ADR 0030 MVP stopgap Typesense collection
the round-3 gateway adapter
(`services/api-gateway/typesense_adapter.go` +
`typesense_client.go`) queries. Per AGENTS.md this is **not** a production
custom index and does not touch the §5.5/§9.6 gate: ADR 0030 stands, and
the 12M numbers in `2026-12-12-typesense-12m.md` (gate breached ~10–37×,
Typesense stopgap only, Hot Index required) are unchanged by this lane.
No live Typesense or Postgres was contacted (directive: httptest fakes +
pure mapping tests only; DB reads env-gated). Uncommitted, in-tree on
`phase1-round3`.

## Files changed

| File | Change |
|---|---|
| `services/typesense-indexer/indexer.go` (new) | Collection schema (pure builder), `Row`/`Cursor`/`RowSource`, `Document` mapping incl. int64-overflow and invalid-row skips. |
| `services/typesense-indexer/client.go` (new) | Minimal bounded Typesense import client: NDJSON upsert import, collection create, typed errors. |
| `services/typesense-indexer/runner.go` (new) | Keyset-paged backfill runner: bounded batches, retry-once on 429/5xx, counts-only `Stats`, dry-run. |
| `services/typesense-indexer/db.go` (new) | Postgres `RowSource` following gateway `items_db`/`items_search_db` patterns. |
| `services/typesense-indexer/cmd/typesense-indexer/main.go` (new) | CLI: env/flag contract mirroring the gateway Typesense wiring, exit codes 0/1/2. |
| `services/typesense-indexer/*_test.go`, `cmd/.../main_test.go` (new) | Schema snapshot, mapping table, httptest-fake runner/client tests, env-gated DB test (skips without `LOCHIN_TEST_DATABASE_URL`). |
| `docs/verification/2026-12-12-phase1-typesense-indexer.md` | This evidence. |

Not edited: gateway adapter/client, `libs/*`, projector, compose, shared
docs, progress log. (Other lanes' uncommitted changes in this tree were
left untouched; see Verification for the one suite failure they caused.)

## Schema vs adapter expectations

`CollectionSchemaFor(name)` (`indexer.go`) is a pure function; the create
payload snapshot is pinned byte-for-byte in `TestCollectionSchemaSnapshot`.
Collection name comes from `LOCHIN_TYPESENSE_COLLECTION`, default `items`
— the gateway client's default (`typesense_client.go:40`).

| Field | Indexer schema | Adapter expectation (evidence) |
|---|---|---|
| `id` | `string`, required | Not read by the adapter. Typesense requires a string id; value = `slug` (slug is unique per item). Bench schema also defines `id` (`ops/bench_typesense.py:152`). |
| `slug` | `string`, `sort` | Search is `query_by=slug` (`typesense_client.go:43`, `:286-287`); the only hit field decoded is `slug` (`typesense_client.go:265-269`, hydration `typesense_adapter.go:242-249`). Bench: sort (`bench_typesense.py:153`). |
| `collection` | `int64`, `facet`, `sort` | **int64 gift_id, not a string public id.** Adapter assumed schema `typesense_adapter.go:28`; facet map `:98-100`; filter resolves public id → decimal gift_id and emits `collection:=N` / `collection:[…]` (`:452-466`); facet values are decimal gift_id text mapped back via the wrapped source with `gift-<id>` fallback (`:220-236`); default sort `collection:asc` (`:300`). Bench used `int32` on synthetic ids (`:154`); real gift_ids exceed int32, hence int64. |
| `num` | `int64`, `sort` | Adapter comment says bench `int32` (`typesense_adapter.go:29`, `bench_typesense.py:155`) but its filter accepts the full uint32 range (`:530-537`) and sorts `num:{asc,desc}` (`:300-302`). Indexer widens to int64 per lane directive: filter text is identical, real values come from an int32 column, nothing wraps. Documented deviation, widening only. |
| `model` / `pattern` / `backdrop` | `string`, `facet` | Adapter facet fields (`:98-100`), string `eq`/`in` leaves (`:469-506`), disjunctive facet search (`:177-189`). Bench `:156-158`. |
| `listed` | `bool`, `facet` | `listed:=true/false` filters (`:508-528`). Bench facet (`:160`). |
| `price_usd_micro` | `int64`, `sort`, `optional` | Best listing's projected USD price (`:30-31`); USD price sort (`:314`); `price_usd_micro:>=0` population filter (`:137-144`, const `typesense_client.go:45-46`). Bench `:159`. Absent (not null/zero) when no USD-priced listing — the adapter assumes absence fails `>=0`. |
| `price_stars` / `price_gram` | `int64`, `sort`, `optional` | **Future extension only.** The adapter rejects STARS/GRAM price sorts today (`:308-312`: no bench-evidenced sortable native field; never approximated via USD). No bench field exists. Indexed now so a future adapter change needs no backfill; labelled as such in schema code comments and here. |

Deliberate non-fields (no new query surface):

- **No separate `gift_id` field.** `collection:int64` *is* the gift_id the
  adapter facets/filters/sorts on. A string `gift_id`/public-id field
  would be unread surface; `Row.CollectionPublicID` (the gateway's
  `COALESCE(c.id,'gift-<id>')` shape) is carried in the source row but
  never emitted into documents (asserted in mapping tests).
- **No `market` / `owner`.** Both exist in the bench schema
  (`bench_typesense.py:161-162`) but the adapter rejects `market` leaves
  and facets (`typesense_adapter.go:119-125`, `:427-431`), and owner
  identity (Q3 was synthetic bench data) must not be copied into a
  stopgap document — nothing here persists bidder/owner identities.

## Row source, mapping, overflow rule

`Row` (`indexer.go`) mirrors gateway DB shapes: `gift_id`, `num`, `slug`,
collection public id, attribute names, `listed`, best USD micro
(`*int64`, from nullable `listings.price_usd_micro` BIGINT,
`ops/postgres/001_foundation.sql:112`), and best native minor-unit text
per currency (`*string`, from `price_native::text`, NUMERIC(38,0) at
`:111`; currency ids 1=STARS/2=GRAM per `items_db.go:161-180`).

`DBRowSource.Fetch` (`db.go`) pages keyset `(gift_id, num) > ($1,$2)`
ordered ascending (the gateway listing order), with the exact population
rules of the DB search path:

- listed = `EXISTS` active (`status=1`) listing (`items_db.go:557-558`);
- best USD = `min(price_usd_micro)` over active listings of any currency
  (`items_search_db.go:134`);
- best native per currency = `min(price_native)` filtered by currency
  (`items_search_db.go:137`), read as `::text` so no precision is lost in
  SQL (the gateway does the same at `items_db.go:235`).

`MapDocument` rules (pure; table-tested):

- Missing price ⇒ field **omitted** from JSON (never `null`, never 0).
  A genuine 0 price is a present value and is emitted.
- Native text is validated through `money.FromMinor`
  (`libs/money/money.go:84-93`: canonical digits, ≤38 digits), then parsed
  to int64. **Above int64 max ⇒ the whole document is skipped and
  counted** (`skipped_overflow`), never wrapped/truncated/clamped —
  adapter sorts treat these as int64 fields, so a wrapped value would
  silently corrupt ordering. Boundary tested: `9223372036854775807`
  accepted, `…808` and 38-digit values skipped.
- Invalid rows (empty slug/attribute, `gift_id<=0`, `num` outside the
  adapter's uint32 range `:530-537`, negative/non-canonical price) are
  skipped and counted (`skipped_invalid`) instead of failing the
  Typesense batch server-side. Skip errors carry only reason + field
  name, never row values.

## Import client, batching, retry semantics

The gateway client cannot be reused (package `gateway`, unexported
search/ping, no import operation), so `client.go` implements the minimal
import client under the same discipline: API key only from the external
file named by `LOCHIN_TYPESENSE_API_KEY_FILE` (sent solely as
`X-TYPESENSE-API-KEY`, never logged or in error strings), no env proxy,
TLS ≥1.2 system roots, **no redirects**, request body cap 32 MiB,
response cap 16 MiB, typed `*ClientError` (unavailable / timeout /
http_status+code / decode / document_failures).

- **Import**: `POST /collections/{name}/documents/import?action=upsert&batch_size=N`,
  raw NDJSON body, `Content-Type: text/plain; charset=utf-8` — the exact
  bench shape (`bench_typesense.py:175`, `:180-184`). One HTTP request
  per mapped batch (default **1000**, `-batch` configurable): the chunked
  lesson of the 12M run (`2026-12-12-typesense-12m.md`: 250k-document
  server-side chunks after single-POST FD exhaustion/OOM) applied at
  bounded indexer scale; never a whole-projection body. HTTP 200 with
  any per-document `{"success":false}` line (counted the bench way,
  `:193-195`), a line-count mismatch, or a malformed line fails the
  batch — a partially applied import is never reported as success.
- **Retry**: exactly **once** per batch, only on HTTP 429/5xx, after
  `-backoff` (default 1s). 400s, document failures, transport and decode
  errors fail the run immediately. Upsert makes the identical-batch
  retry idempotent.
- **Create**: behind `-create` only. Endpoint/payload:
  `POST /collections` with `{"name":…,"fields":[…]}` — the only create
  shape evidenced in-repo (`bench_typesense.py:149-169`). Note: the lane
  directive suggested `PUT /collections/{name}`; no in-repo evidence
  shows that shape, so it is **not** used and the POST choice is recorded
  here as the assumption to verify live. HTTP 409 (already exists) is
  tolerated so `-create` is idempotent; other statuses fail typed.
- **Dry-run** (`-dry-run`): prints the schema JSON, then mapped sample
  documents as NDJSON lines (real rows when `LOCHIN_DATABASE_URL` is set,
  bounded by `-limit`; schema-only otherwise). No Typesense client is
  constructed, no network call is possible; `-create`+`-dry-run` is a
  usage error.
- **Logs** are counts-only (`rows_read`, `documents`, `batches`,
  `retries`, `skipped_overflow`, `skipped_invalid`) per batch and at
  completion. Exit codes: 0 ok, 1 operational, 2 usage/config.

Env/flags: `LOCHIN_DATABASE_URL` (required; dry-run-only for samples),
`LOCHIN_TYPESENSE_URL`, `LOCHIN_TYPESENSE_API_KEY_FILE`,
`LOCHIN_TYPESENSE_COLLECTION` (default `items`); flags `-batch` (1000),
`-limit` (0=unlimited rows; smoke), `-timeout` (120s, the bench
per-request bound — bulk write, not the gateway's 5s search bound),
`-backoff` (1s), `-create`, `-dry-run`.

## Verification (no live Typesense/Postgres)

```text
go vet ./services/typesense-indexer/...                    PASS
go test ./services/typesense-indexer/... -count=1          PASS (both packages)
go run ./services/typesense-indexer/cmd/typesense-indexer -dry-run   exit 0, schema on stdout
TestDBRowSourceFetchAgainstTestDB                          SKIP (LOCHIN_TEST_DATABASE_URL unset)
go vet ./...                                               PASS
go test ./... -count=1                                     PASS (all packages)
```

Coverage: schema JSON snapshot (byte-exact) + default/custom collection
names + no-`gift_id`-field assertion; mapping table (full/unlisted/USD-only/
zero-price documents byte-exact, int64-max accepted, `max+1` and 38-digit
overflow skips, 9 invalid-row cases, public-id non-leakage); httptest fake
Typesense capturing bodies (batch splitting 3/3/1 at `-batch 3` with
`action=upsert&batch_size=N`, API-key header, content-type; retry-once
500→success = 2 attempts/1 retry; persistent 502 = exactly 2 attempts then
typed failure; 400 = 1 attempt, typed `http_status`; 200 with
`success:false` lines = typed `document_failures`, no retry; overflow doc
absent from body and counted; invalid doc counted; `-limit` caps rows;
dry-run = 0 network requests; create 201 and 409-tolerated with exact
schema payload asserted); client config validation mirroring the gateway;
cmd env parsing (defaults, key-file trimming/missing/empty, collection
validation) and usage exits. The DB SQL itself is **unexecuted** in this
lane (env-gated test skips) — see Limits.

Full-suite note: an earlier `go test ./...` run failed only in
`services/scheduler` (a concurrent lane's in-progress `ton_live.go`
syntax error in this shared tree; none of those edits are in
`services/typesense-indexer/`). It was re-run after that lane landed:
`go vet ./...` and `go test ./... -count=1` now pass for all packages.

## Server run sequence (test server, isomorphic to ops/server-testing.md)

On the dedicated server (`/home/ubuntu/lochin-testing`, loopback only),
with the API key in an external file outside the repo
(e.g. `/home/ubuntu/.lochin-secrets/typesense-api-key`, `chmod 600`) and
`ulimit -n 65535` in the shell (the 12M FD-exhaustion lesson; the indexer
itself is sequential, but the Typesense container sizing lesson stands):

```sh
cd /home/ubuntu/lochin-testing
export LOCHIN_DATABASE_URL='postgres://…'            # from the isolated stack env; never committed
export LOCHIN_TYPESENSE_URL='http://127.0.0.1:<typesense-port>'
export LOCHIN_TYPESENSE_API_KEY_FILE=/home/ubuntu/.lochin-secrets/typesense-api-key
export LOCHIN_TYPESENSE_COLLECTION=items
go build -o /tmp/typesense-indexer ./services/typesense-indexer/cmd/typesense-indexer

# 1. Create collection (+ prove end-to-end with one real document; 409 tolerated on re-run)
/tmp/typesense-indexer -create -limit 1

# 2. Dry-run: schema + real sample NDJSON, zero Typesense network calls
/tmp/typesense-indexer -dry-run -limit 100

# 3. Bounded smoke import, then verify counts before any full run
/tmp/typesense-indexer -batch 1000 -limit 10000
#    expect: rows_read = documents + skipped_overflow + skipped_invalid;
#    GET /collections/items num_documents == documents imported so far (fresh collection)

# 4. Full backfill (idempotent upserts; safe to re-run after a failure)
/tmp/typesense-indexer -batch 1000
#    expect: same count identity; num_documents == total documents
```

Enabling the gateway `typesense` backend
(`LOCHIN_SEARCH_BACKEND=typesense`) is a separate, later step after the
counts above match — not done in this lane.

## Honest limits

- **Nothing live-verified**: collection-create semantics beyond the bench
  POST shape, multi-field `sort_by`, integer bracket lists, backtick-quoted
  spaced facet values, and absent-optional filter behaviour are inherited
  adapter assumptions (see the adapter evidence doc). A mismatch surfaces
  as typed import/search errors, never silently wrong results, but must be
  confirmed on the test server before any deployment selects this backend.
- **DB SQL unexecuted here**: `db.go` follows gateway patterns but was not
  run against Postgres in this lane (env-gated test skips); run it with
  `LOCHIN_TEST_DATABASE_URL` on the disposable DB first.
- **Snapshot backfill only**: no mutation stream, checkpoints, or deletion
  handling. Re-running upserts the current projection; rows deleted from
  Postgres would linger in Typesense — a rebuild into a fresh collection
  (operator procedure) is the documented remedy, not built here.
- **Performance unmeasured**: per-batch request + lateral-join cost at
  full projection scale is unknown (the 12M bench import streamed a file;
  it does not measure this DB-backed path). Batch size is tunable via
  `-batch`; the 12M container RAM/concurrency limits are unchanged.
- `price_stars`/`price_gram` are indexed but unread today (adapter rejects
  native sorts); facet floors remain empty on the Typesense path, exactly
  as in the round-3 adapter — unchanged, not regressed.
