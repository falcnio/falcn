# Lochin web (v0)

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

## Routes (v0 slice)

- `/` — searchable catalog (200 collections per page), exact-slug shortcut,
  sampled-listing filter; API reads revalidate after 60 seconds
- `/collections/[id]` — SSR facets (URL filter state), responsive
  poster grid with an explicit cursor load-more button, attribute floors
- `/items/[slug]` — poster + lazy Lottie, attributes/rarity, owner,
  exact saved listing prices, last check and recorded activity (first 20 events)
- `/coverage` — per-collection coverage table (nulls stay null)
- `POST /api/revalidate` — tag revalidation webhook (`x-revalidate-secret`)
- `/backend/v1/items` (GET), `/backend/v1/media:resolve` (POST) — bounded
  transport aliases for the corresponding existing OpenAPI endpoints;
  inject the server key, preserve upstream responses, reject other paths,
  cap POST bodies at 64 KiB and requests at ten seconds. No new domain API.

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
and media reads, and proxy bounds. `npm run smoke -- --serve` keeps that
synthetic preview running for browser interaction checks. No live data,
database or external source is needed.

Docker: `docker build -t lochin-web .` (standalone output, port 3000).
