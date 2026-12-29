# Falcn web (v0)

Professional web app per plan §19.1 + [ADR 0041](../docs/decisions/0041-web-app-framework.md):
Next.js App Router + TypeScript, server-side rendered, API-first thin
client of the public Go gateway API. No direct database access.

Current delivery scope is the [gift-browsing MVP](../docs/mvp-scope.md).
Full backfill, high-load certification and later platform modules are
deferred while this user flow is completed.

## Run

```sh
npm install
npm run types     # regenerate lib/api-types.ts from ../api/openapi.json
npm run dev       # http://localhost:3000 (needs gateway on LOCHIN_API_URL)
```

Env (server-side only, never `NEXT_PUBLIC_`):

| Var | Default | Meaning |
|---|---|---|
| `LOCHIN_API_URL` | `http://127.0.0.1:8080` | Runtime gateway base for SSR and the browser proxy |
| `LOCHIN_API_KEY` | _(unset)_ | Server-only `X-API-Key` for SSR and proxied reads |
| `REVALIDATE_SECRET` | _(unset)_ | Enables `POST /api/revalidate` (on-demand ISR by tag) |

Without a gateway DB the pages render honest "unavailable" states —
missing data is never fabricated or labelled fresh.

## Routes

- `/` — searchable catalog (200 collections per page), exact-slug shortcut,
  sampled-listing filter, live totals; API reads revalidate after 60 seconds
- `/collections/[id]` — SSR facets (URL filter state), responsive
  poster grid (auto-loading cursor pages + explicit button), attribute floors
- `/items/[slug]` — poster + lazy Lottie (single-media endpoint fallback),
  attributes/rarity bars, owner, exact saved listing prices with §13.5
  freshness/stale badges, last check and paginated recorded activity
- `/search` — POST `/v1/items:search`: collection/model/pattern/backdrop/
  market facets with counts and floors, listed/currency filters, num range,
  per-currency price sorts, exact total, cursor paging (all in the URL)
- `/lookup` — POST `/v1/items:batchGet` for up to 500 slugs; found cards and
  explicit not-found chips
- `/compare` — side-by-side comparison of up to 4 items (batchGet);
  cards site-wide feed it via the compare tray (`+` button, localStorage)
- `/usernames`, `/numbers` — state-filtered name tables with exact lookup;
  `/usernames/[username]`, `/numbers/[number]` — detail pages
- `/coverage` — per-collection coverage table + totals (nulls stay null)
- `/status` — gateway status/liveness/readiness, feature flags shown
  honestly (disabled stays disabled), coverage totals, FX ticks table
- `/developers` — live OpenAPI catalog rendered from `GET /v1/schema`
  with try-it links into the pages above
- Header FX chip (streamed, cached) shows latest GRAM/STARS USD ticks or
  an explicit unavailable state; `/` focuses search, theme toggle persists
- `POST /api/revalidate` — tag revalidation webhook (`x-revalidate-secret`)
- `/backend/...` — bounded transport aliases for the read endpoints the
  browser islands use (`GET v1/items`, `v1/fx`, `v1/schema`,
  `v1/items/{slug}/media|history`; `POST v1/media:resolve`,
  `v1/items:search`, `v1/items:batchGet`); inject the server key, preserve
  upstream responses, reject other paths (metrics stays 404 here), cap
  POST bodies at 64 KiB and requests at ten seconds. No new domain API.

Posters come from the media API, then load directly from their upstream
URLs. Unavailable posters leave a numbered placeholder. The preview notice
labels saved observations; this slice does not claim live prices/coverage.

## Verify

```sh
npm run typecheck
npm run build
npm run smoke
```

The smoke starts an ephemeral synthetic API requiring a fake key and a
loopback Next server on port 3100, then stops both. It checks search,
filters, posters, exact fractional money, activity, authenticated cursor
and media reads, proxy bounds, and the search/status/developers/lookup/
compare/name-detail pages plus their proxied endpoints.
`npm run smoke -- --serve` keeps that synthetic preview running for
browser interaction checks. No live data, database or external source is
needed. CI runs this suite on Node 22 (`.github/workflows/ci.yml` `web` job).

Docker: `docker build -t falcn-web .` (standalone output, port 3000).
