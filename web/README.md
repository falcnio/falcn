# Lochin web (v0)

Professional web app per plan §19.1 + [ADR 0041](../docs/decisions/0041-web-app-framework.md):
Next.js App Router + TypeScript, server-side rendered, API-first thin
client of the public Go gateway API. No direct database access.

## Run

```sh
npm install
npm run types     # regenerate lib/api-types.ts from ../api/openapi.json
npm run dev       # http://localhost:3000 (needs gateway on LOCHIN_API_URL)
```

Env (server-side only, never `NEXT_PUBLIC_`):

| Var | Default | Meaning |
|---|---|---|
| `LOCHIN_API_URL` | `http://127.0.0.1:8080` | Gateway base for SSR fetches + `/backend/*` rewrite |
| `LOCHIN_API_KEY` | _(unset)_ | Optional server-only `X-API-Key` for SSR fetches |
| `REVALIDATE_SECRET` | _(unset)_ | Enables `POST /api/revalidate` (on-demand ISR by tag) |

Without a gateway DB the pages render honest "unavailable" states —
missing data is never fabricated or labelled fresh.

## Routes (v0 slice)

- `/` — collections + coverage summary (ISR 60 s)
- `/collections/[id]` — SSR facets (URL filter state), virtualized
  item grid with cursor loading, floors
- `/items/[slug]` — poster + lazy Lottie, attributes/rarity, owner,
  listings, freshness (`seq`, checked/updated)
- `/coverage` — per-collection coverage table (nulls stay null)
- `POST /api/revalidate` — tag revalidation webhook (`x-revalidate-secret`)

## Verify

```sh
npm run typecheck
npm run build
```

Docker: `docker build -t lochin-web .` (standalone output, port 3000).
