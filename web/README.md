# Falcn web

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
| `AUTH_URL` | _(required for sign-in)_ | Fixed site origin; HTTPS except on loopback |
| `AUTH_SECRET` | _(required for sign-in)_ | Random secret, at least 32 characters; never exposed to clients |
| `AUTH_GITHUB_ID` | _(required for sign-in)_ | GitHub OAuth App client ID |
| `AUTH_GITHUB_SECRET` | _(required for sign-in)_ | GitHub OAuth App client secret |
| `REVALIDATE_SECRET` | _(unset)_ | Enables `POST /api/revalidate` (on-demand ISR by tag) |

Without a gateway DB the pages render honest "unavailable" states —
missing data is never fabricated or labelled fresh.

## Routes

- `/` — static landing HTML, bundled fonts and browser-only hotlinks for featured media. No gateway request
- `/login` — GitHub sign-in; clear setup/cancellation states; safe return to the requested workspace view
- `/collections` — authenticated catalog, 50 collections per cursor page; exact-slug shortcut and page-scoped collection/listing filters; successful GETs revalidate after 60 seconds
- `/collections/[id]` — SSR facets (URL filter state), responsive
  poster grid (explicit cursor paging; optional media resolves after items render), attribute floors
- `/items/[slug]` — poster + lazy Lottie (single-media endpoint fallback),
  attributes/rarity bars, owner, exact saved listing prices with §13.5
  freshness/stale badges, last check and paginated recorded activity
- `/search` — POST `/v1/items:search`: collection/model/pattern/backdrop/
  market facets with counts and floors, listed/currency filters, num range,
  per-currency price sorts, exact total and cursor paging (all in the URL). Attribute counts/floors are opt-in with `counts=true`; results never wait for poster resolution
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
- Responsive top navigation and mobile menu, persistent light/dark workspace theme, keyboard `/` to search, and synthetic-preview labeling in the test harness
- FX rates remain on `/status`; they do not delay the landing page or workspace navigation
- `POST /api/revalidate` — tag revalidation webhook (`x-revalidate-secret`)
- `/backend/...` — bounded transport aliases for the read endpoints the
  browser islands use (`GET v1/items`, `v1/fx`, `v1/schema`,
  `v1/items/{slug}/media|history`; `POST v1/media:resolve`,
  `v1/items:search`, `v1/items:batchGet`); inject the server key, preserve
  upstream responses, reject other paths (metrics stays 404 here), cap
  POST bodies at 64 KiB and use route-specific timeouts aligned with the gateway.
  All allowed aliases require a verified web session, return 401 without one,
  and set private/no-store response headers. No new domain API.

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
loopback Next server on port 3100, then stops both. It creates encrypted
synthetic session cookies using Auth.js itself, with a random per-run secret.
It verifies anonymous/invalid/expired-session rejection, safe return URLs,
GitHub authorization scope/PKCE/state/CSRF cookies, sign-out, zero gateway
requests from the landing page, and the existing workspace flows. It checks search,
filters, posters, exact fractional money, activity, authenticated cursor
and media reads, proxy bounds, and the search/status/developers/lookup/
compare/name-detail pages plus their proxied endpoints.
`npm run smoke -- --serve` keeps that synthetic preview running for
browser interaction checks. No live data, database or external source is
needed. CI runs this suite on Node 22 (`.github/workflows/ci.yml` `web` job).

Docker: `docker build -t falcn-web .` (standalone output, port 3000).

## GitHub sign-in setup

Copy the placeholders from `.env.example` into an untracked `.env.local` (or
use your deployment secret store). Set the four `AUTH_*` values at runtime.
Generate `AUTH_SECRET` with `node -e "console.log(require('node:crypto').randomBytes(48).toString('base64url'))"`
and save it securely; do not paste it into chat or commit it.

Create a GitHub OAuth App with homepage equal to `AUTH_URL` and callback
`<AUTH_URL>/api/auth/callback/github`. Use a separate OAuth App for local
`http://127.0.0.1:3000` and the hosted HTTPS origin. The fixed origin avoids
trusting arbitrary forwarded hosts. Configure the trusted reverse proxy to
forward the real HTTPS scheme; cookies use Secure on HTTPS, HttpOnly and
SameSite=Lax. No provider access tokens are stored in the session or sent to
the browser. Only GitHub ID and public login enter the encrypted cookie; the
public session exposes login and expiry. Session lifetime is seven days;
sign-out clears the current browser cookie. Cookie sessions have no database
revocation list; rotate AUTH_SECRET to invalidate all sessions if needed.

Every workspace page is protected before rendering via Next proxy, with a
second session check in the workspace layout. `/backend` independently checks
the session before reading a request body or reaching the gateway. There is
no environment flag that bypasses authentication. `/`, `/login`, `/coverage`,
and `/status` remain public; this preserves the plan's transparency pages.
The domain Go API retains its existing API-key policy. GitHub login does not
issue developer keys or grant partner writes, trading, or administration.
The Auth.js transport has its own [OpenAPI contract](openapi.json); domain
responses still follow [the gateway contract](../api/openapi.json).

`npm run smoke -- --serve` keeps the synthetic design preview running. The
printed fixture-controls origin has a `/__preview-login` route that sets a
synthetic Auth.js cookie for browser checks, then opens `/collections`. That
route exists only in the test fixture process, is bound to loopback, and is
absent from the Next application and Docker runtime. The synthetic banner
requires `LOCHIN_SYNTHETIC_PREVIEW=1` (display only, never an auth bypass).
Do not use GitHub's actual authorization flow with the synthetic credentials.

The landing and sign-in views hotlink featured model artwork from
[@GiftChanges](https://t.me/GiftChanges) directly in the browser. The
source credit is on the public status page. These editorial examples use
no user credentials and do not represent indexed items or current prices.
The browser needs access to api.changes.tg for posters and TGS playback.
The landing keeps a single featured Lottie player across sections.
Background previews use distinct collections and lazy posters. A desktop
mouse hover starts only the selected preview, and leaving it destroys the
player. Mobile and reduced-motion visitors keep still background previews.
No artwork is stored in the repository.
Data pages keep exact money and source freshness.
Connection errors offer retry/status actions; missing source data remains
unknown. The 50-row catalog filters apply to the current cursor page.

References: [Auth.js GitHub configuration](https://authjs.dev/getting-started/providers/github),
[GitHub OAuth and PKCE](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/authorizing-oauth-apps).
