# ADR 0041: Web app framework — Next.js (App Router), API-first SSR

Status: accepted direction; implementation spike pending (see gate below).
Date: 2026-12-12. Plan: §5.2/§5.4/§5.5, §11.1, §19.1, §20.2 Phase 1,
Appendix D. Supersedes: the embedded static shell in
`services/api-gateway/web/index.html` as the target web architecture
(the shell stays until route parity, below).

## Context — what the plan actually requires

The plan never named a frontend framework. It fixes only these
constraints, which drive this choice:

- **Server-side rendered** web app for SEO and shareable links (§19.1):
  home, collection, item, owner/portfolio, username/number explorers,
  auctions, history/time-travel, API docs.
- **API-first** (§11.1): the web app is just another client of the same
  public API. If the UI can show it, the API can return it. No direct
  database access, no private web-only data path.
- **Scale**: 12M items today, designed for 50M (§4.2). Item and facet
  URLs are effectively unbounded — the rendering/caching strategy must
  assume most pages are never visited and must not be prerendered.
- **Experience** (§19.1): filtering feels instant (~100 ms), full
  filter state in the URL, cursor infinite scroll with virtualized
  grids, animation on hover/in-view, compare up to 4, dark mode,
  mobile-first, EN/RU/UZ+ localization, WCAG AA incl. reduced motion.
- **Team**: 1 frontend FTE (§20.3). Hiring pool and ecosystem depth
  matter as much as raw framework speed.
- Backend is Go; the public API is REST/JSON with OpenAPI 3.1 as the
  source of truth (§11.1). Deployment target is managed Kubernetes +
  Cloudflare CDN (§5.5), not a frontend-vendor platform.

## Research (2026-12-12)

Official docs and 2026 production comparisons were reviewed for
Next.js, React Router v7 (framework mode, ex-Remix), Nuxt, SvelteKit,
and Astro. Consensus across sources: there is no universally "fastest"
framework — warm SSR timings for Next.js vs React Router are
effectively identical, and the deciding factors are workload fit,
caching model, ecosystem, and team fit. Astro wins for content-heavy
sites with near-zero JS; SvelteKit ships the least JS; Next.js has the
largest React ecosystem and the most complete per-route
SSR/SSG/ISR + streaming + cache-tag story.

| Criterion (Lochin-weighted) | Next.js | React Router v7 fw | Nuxt | SvelteKit | Astro |
|---|---|---|---|---|---|
| SSR + streaming + partial prerender | ✅ RSC, Suspense streaming, Cache Components | ✅ SSR/prerender, loaders | ✅ hybrid per route | ✅ SSR/prerender | ✅ SSR optional |
| Per-URL caching / on-demand ISR at 12M pages | ✅ tags + revalidate, app-shell fallback | ⚠️ CDN/HTTP caching only, no built-in ISR tags | ⚠️ route rules + Nitro cache | ⚠️ prerender entries, manual cache | ⚠️ on-demand SSR, islands-first |
| Ecosystem, hiring, component libs | ✅ largest (React) | ✅ large (React, smaller fw) | ⚠️ Vue-large | ⚠️ smaller | ⚠️ content-focused |
| Client JS for a facet/grid-heavy app | ⚠️ React runtime (mitigate: RSC-first, islands only) | ✅ leaner runtime | ⚠️ Vue runtime | ✅ least JS | ✅ zero JS until islands — but most of this app *is* islands |
| TypeScript + OpenAPI-generated client | ✅ first-class | ✅ first-class | ✅ | ✅ | ✅ |
| Virtualized grid / data libraries | ✅ TanStack Virtual/Query etc. | ✅ same React libs | ⚠️ Vue equivalents exist | ⚠️ fewer | ⚠️ via islands |
| i18n (EN/RU/UZ) | ✅ mature (e.g. next-intl pattern) | ✅ manual/lib | ✅ Nuxt i18n module mature | ⚠️ via paraglide/libs | ✅ built-in i18n routing |
| Deployment lock-in risk | ⚠️ best on Vercel; **standalone Node Docker is supported** — must self-host that way | ✅ any server | ✅ Nitro presets | ✅ adapters | ✅ anywhere |
| Fit verdict | **Chosen** | Credible runner-up if RSC caching proves painful in spike | Only if team is Vue-first (it is not) | Only if bundle size becomes the top constraint | Docs/marketing only, not the product app |

## Decision

**Build the professional web app as Next.js (App Router) + TypeScript,
deployed as a standalone Node server in Docker/Kubernetes behind the
CDN — not Vercel-dependent.** Server Components are the default;
Client Components are small interactive islands (facet controls, grid,
compare, animation, theme). Pin the exact Next.js/React versions at
scaffold time to the then-current stable and record them here; do not
chase versions mid-build.

Supporting stack (adopt unless the spike below proves a problem):
Tailwind CSS + Radix-based components (shadcn/ui pattern) for
accessible primitives; TanStack Query for client-side refetch during
facet interaction; TanStack Virtual for the item grid; type-safe
URL search-param state for filters; next-intl-style locale routing;
lazy Lottie (`localStorage`-free, in-view/hover only, off with
`prefers-reduced-motion`); Playwright + axe + Lighthouse CI.
API types are generated from the gateway OpenAPI document in CI —
drift fails the build.

## Target architecture

```
Browser ──► CDN (Cache-Tag / Cache-Control) ──► Next.js SSR (standalone Node)
                                                   │  affirm: RSC fetch, server-only credentials
                                                   ▼
                                        Lochin public API (Go gateway, §11)
                                                   │
                                        query/index service ──► Postgres state
```

- The Next.js server fetches **only the public API** (same routes any
  client may call; server-side calls may use a non-public credential
  tier, but the payloads are identical — no web-only fields).
- No BFF business logic and no database access from `web/`. A thin
  same-origin proxy is allowed only if auth/cookie handling ever
  requires it, and must stay transport-only.
- Client islands call the public API directly for filter refetches;
  navigation/filter changes are URL-driven (`searchParams`) so every
  view is shareable and SSR-reproducible (§19.1).
- Media stays hotlink-only until rights clear (§16/§10): poster and
  Lottie URLs come from the API media fields; nothing is mirrored by
  the web tier.

## Rendering and caching per route (the 12M-page rule)

| Route | Strategy |
|---|---|
| `/` home, `/coverage`, `/status`, methodology/docs | SSG/ISR (short revalidate), CDN-cached |
| `/collections/{id}` | ISR on-demand; `generateStaticParams` only for a small popular set, app-shell + streaming for the rest |
| Collection facet combinations | Dynamic SSR, `noindex` + canonical to the unfaceted collection URL; excluded from sitemaps. Never prerendered — facet URLs are unbounded |
| `/items/{slug}` | On-demand ISR with cache tag per slug (+ collection tag); revalidated when the projector emits listing/media changes for that slug |
| `/usernames`, `/numbers`, `/auctions`, history | ISR on-demand like items; `as_of` views dynamic (noindex) |
| API docs | Generated from OpenAPI at build/serve time |

Sitemaps are segmented and list only the indexable subset (collections,
curated/popular items) — publishing millions of thin item URLs creates
crawl backlog without ranking benefit. Facet crawl control uses
`noindex` + canonical (not `robots.txt` blocks, which would prevent
the `noindex` from being seen).

Performance budgets to enforce in CI: streaming shell first paint,
per-route JS budget, LCP/INP/CLS targets, and the §19.1 "filtering
feels instant" bar on top of the API's own latency targets (§20.1).

## Spike gate before full build

1. Scaffold `web/` (Appendix D layout) with two routes only —
   collection and item — against the real gateway API on fixture data.
2. Prove: streaming SSR, on-demand ISR + slug tag revalidation from a
   gateway/projector signal, URL filter state round-trip, virtualized
   grid over cursor pages, generated OpenAPI types in CI.
3. Measure TTFB/LCP/INP and shipped JS on the dedicated test server
   (no heavy local runs). If RSC caching semantics fight the Go API's
   cache headers, fall back to evaluating React Router v7 framework
   mode with HTTP/CDN caching — record the outcome in this ADR.
4. Only then migrate pages from the embedded shell; remove
   `services/api-gateway/web/index.html` at parity (gateway serves
   API only). The Telegram Mini App (Phase 4) reuses components later;
   it is not built now.

## Explicitly not claimed

No web code is changed by this ADR. No version is pinned, no SLO is
met, and the embedded shell remains the only served web until the
spike passes. Known trade-offs accepted: React's JS weight vs
SvelteKit (mitigated by RSC-first rendering), Next.js caching-model
complexity (mitigated by the spike gate + CDN-level cache headers from
the Go API as the baseline), and ecosystem gravity toward Vercel
(mitigated by standalone-Docker deployment as a hard requirement).

## Spike outcome (2026-12-12, branch `web-app-v0`)

Implemented under `web/`: Next.js 16.5.1 App Router + React 19 +
TypeScript strict + Tailwind v4, standalone output. Routes `/`,
`/collections/[id]`, `/items/[slug]`, `/coverage` (all SSR against
the public API only, OpenAPI types generated in CI-checkable form via
`openapi-typescript`), URL-driven facet filters, TanStack Virtual
grid with cursor loading over the same-origin `/backend` rewrite,
poster-first MediaViewer with lazy/dynamic Lottie (reduced-motion
honoured), and `POST /api/revalidate` for tag-based on-demand ISR.
The gateway's embedded shell is **not** retired yet — it stays until
the remaining §19.1 pages (owner, usernames/numbers, auctions,
history, docs) reach parity in this app.

Gate evidence (light, local): `npm run typecheck` clean,
`npm run build` succeeds (home/coverage ISR-prerendered, collection/
item dynamic on-demand), and a fixture-gateway smoke passed all
checks — home/collection/item/coverage SSR content, exact-money
formatting (`140,000 STARS`), `/backend` rewrite, and the
revalidate webhook's fail-closed 503 without a secret. Not yet
proven: Docker image build/run, real-data performance (LCP/INP/JS
budgets on the test server), locale routing (strings centralized in
`lib/i18n.ts` with EN active; RU/UZ dictionaries stubbed), and any
page beyond the four above. Versions pinned in `web/package-lock.json`
at scaffold time per this ADR.

## Sources (accessed 2026-12-12)

- Next.js docs — Server and Client Components; Caching; ISR and
  ISR with Cache Components; `generateStaticParams`
  (https://nextjs.org/docs/app)
- React Router docs — modes/framework mode (https://reactrouter.com)
- SvelteKit docs — introduction/project types (https://kit.svelte.dev/docs)
- Astro docs — why Astro / islands (https://docs.astro.build)
- 2026 framework comparisons (Next.js vs React Router v7 vs Nuxt vs
  SvelteKit vs Astro): workload-fit consensus, warm-SSR parity,
  ecosystem/caching differences as tabulated above.
- Large-catalogue SEO guidance: segmented sitemaps, facet crawl-budget
  control, index only the subset that earns it.
