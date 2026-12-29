# Web redesign and GitHub access — 2026-12-29

Owner scope: redesign layout/colors/motion, add a landing page and GitHub
sign-in, improve slow/unavailable UI states. The owner subsequently required
UI review and approval before production deployment. No deployment,
infrastructure, ingestion, gateway, database or migration change was made.

Reread the project plan, especially §§5.1, 10.9–10.10, 11, 13.5, 14, 16,
19.1/19.5 and 20, the MVP scope amendment and the latest containment log.
The original plan and unpassed production/coverage/load gates are preserved.

## Implementation and causes addressed

- `/` is prerendered static HTML without a gateway request. The previous
  backend-dependent homepage becomes `/collections` inside the workspace.
- The owner's falcn.html supersedes the first charcoal/lime direction.
  Fonts are bundled locally. The navy-and-gold landing, sign-in, catalog,
  public data views and workspace share typography and top navigation.
  The user can switch the workspace between light and dark modes.
- Chose featured gift models from the per-collection records in
  [Sales Tracker's historical report](https://salestracker.tg/guides/most-expensive-telegram-gifts).
  These are model examples rather than an all-time top five or live prices.
  Browser hotlinks to the [GiftChanges model endpoint](https://api.changes.tg/openapi.json)
  provide the TGS files and transparent stills. All five models returned
  compressed 512-square, 60 fps, 180-frame animations. The browser loads
  the light SVG Lottie player dynamically and retains a poster fallback.
  No Telegram artwork is stored, served or transformed on the web server.
  The source credit is in the public status page's Media sources section.
  The owner subsequently chose Plush Pepe, Cozy Galaxy as the default.
  Its [model metadata](https://api.changes.tg/model/plushpepe/Cozy%20Galaxy/info)
  and PNG responded successfully. Its existing TGS returned 17,737 bytes
  and 180 frames at 60 fps. This is an upstream embed, with no copy in source.
- One player follows the scroll through all four sections using translation
  only. The model changes on explicit selection. Replaced the perspective
  flip, per-section instances and midpoint text fading after owner review.
  Section headings, descriptions and actions now stay together in document
  flow. The public footer has navigation only. No pause control is rendered.
- Full-page sign-in uses destination-specific copy and the same featured
  model's poster. The server action and session protections are unchanged.
- Catalog no longer waits for an unrelated coverage aggregate or retries a
  failed aggregate automatically. Catalog pages contain at most 50 collections;
  search/listing filters explicitly apply to the current cursor page.
- Collection header, attribute options and items start concurrently and stream
  independently. Initial pages contain 60 items. Poster batches resolve after
  item rendering. Cursor pages require an explicit action, and cards/facet
  links disable eager prefetch. Item history/media fallback stream separately
  from attributes and exact prices. Search defaults to results-only; counts
  and floors are opt-in with `counts=true`, without automatic expensive retry.
- Request budgets match the existing gateway ceilings rather than applying
  25 seconds to every route. This does not accelerate the underlying SQL.
  Source load, real-data latency, production LCP/INP/CLS and sustained load
  remain unmeasured. Missing supply/ownership/FX is not fabricated.
- Public coverage renders at request time, avoiding build-time unavailable
  HTML being reused as the page. Successful API GETs keep short revalidation;
  health/status use no-store. Connection failures in core views offer retry
  and service-status actions; empty data has its own state.

## Authentication boundary

- Pinned `next-auth@5.0.0-beta.32` (Auth.js). GitHub only; explicit `read:user`
  scope, PKCE and state. The public profile reader drops everything except
  ID/login, without querying private emails. Only ID/login enter the encrypted
  seven-day cookie; the session response exposes login/expiry. Tokens, email
  and repository access are not retained in the session.
- Next proxy gates workspace HTML/RSC routes before rendering; the workspace
  layout checks again. `/backend` independently denies missing/invalid/expired
  sessions with 401 before touching gateway credentials or request bodies.
  Allowed responses use private/no-store and Vary: Cookie. Existing allowlist,
  64-KiB POST limit and server-only gateway credentials remain in force.
- Landing/login and plan-required coverage/status transparency pages remain
  public. GitHub access covers available workspace read tools, not domain API
  key issuance, partner writes, administration or trading.
- Missing OAuth configuration fails closed, with an honest setup message on
  login and 503 from auth handlers. A fixed AUTH_URL is required: HTTPS apart
  from loopback development. Secrets are runtime-only placeholders documented
  in `web/.env.example`. No real OAuth credentials were supplied or generated.
- Stateless logout clears the current browser cookie; there is no server-side
  per-session revocation store. Rotate AUTH_SECRET to invalidate all cookies.
  The integration remains on Auth.js v5's pinned beta release. Live GitHub
  callback/token exchange and deployed HTTPS cookies require real credentials
  and verification before public enablement.
- Added a separate Next transport contract, `web/openapi.json`. The Go domain
  API and its generated types were not changed. Auth.js documentation and
  GitHub's documented PKCE support were checked against primary sources.

## Verification

- `npm run typecheck`: passed.
- `npm run build`: passed; `/` is static, auth/data pages dynamic, proxy built.
- Authenticated synthetic real-HTTP smoke: passed anonymous HTML redirects,
  proxy 401 with no upstream call, invalid/expired session denial, safe login
  return URLs, minimal sessions, catalog cursors, filtering, media aliases,
  exact nine-decimal GRAM formatting, recorded history, search/names/compare/
  lookup/status/developer pages and proxy size/route restrictions.
- The extended smoke also verified GitHub authorization URL generation with
  `read:user`, S256 PKCE, state and an HttpOnly verifier cookie, plus CSRF-backed
  sign-out expiring the current session cookie. These are local protocol checks;
  no external token exchange or live GitHub account was used.
- Local warm static-home HTTP observations completed in 12.2/12.7 ms with zero
  gateway calls. This is a workstation sample against synthetic infrastructure,
  not a browser Web Vital, production comparison or SLO claim.
- Web auth OpenAPI 3.1 document validated with `openapi_spec_validator`.
- `go vet ./...` and `go test ./...`: passed. Python real gateway/OpenAPI suite:
  298 tests in 26.409 s, OK, one skipped. Existing fixture ResourceWarnings
  were observed; no backend files changed. Windows host: Linux-only race run
  was not performed. No storage changes, Docker run or DB-integrity claim.
- First design browser review: desktop landing/sign-in/catalog/gallery and 390-pixel mobile
  landing. FAQ expansion and hotlinked synthetic posters verified. The browser
  viewport override applies to the active tab; mobile width was confirmed from
  the DOM before capture. A five-pixel decorative orbit overflow was found and
  corrected with clipping on the landing container; the final mobile document
  has clientWidth=scrollWidth=375 at innerWidth=390. Mobile workspace navigation
  opens and routes to search. Explicit gallery paging was verified 60 → 120
  cards in the browser. The final build and extended smoke passed after these
  layout corrections.
- Screenshots saved outside source in the chat's visualizations workspace.
  Local preview binds to loopback. Its fixture-only session helper uses a random
  per-run secret and synthetic identity; it is absent from the application and
  Docker runtime. Synthetic data is labeled in the workspace.

## Final gift preview review

- The asset inventory uses separate collections per spot. The HTTP smoke
  checks initial HTML for duplicates within each view and across both views,
  with the single exception of the shared lead model. The 61 background
  spots are fixed within responsive margins to prevent reshuffling on scroll.
- Probed the 61 preview endpoints with HEAD and checked each TGS response
  in memory for a 512-square composition and no external raster dependencies.
  The backgrounds use lazy PNGs. Desktop mouse hover for 120 ms starts
  the corresponding TGS. Pointer exit unmounts it. Touch and reduced motion
  retain stills. Thumbnail previews do not start on page load.
- Verified at desktop width 1440 that all 14 sign-in previews loaded,
  the Amethyst hover mounted exactly one ready SVG player and leaving
  restored zero. The same check on the traits section retained one featured
  player while the preview count changed from zero to one and back. At
  width 390, background previews were still and did not capture input.
  Media remains dependent on the external provider.
- Final frontend typecheck, build and synthetic smoke passed. Static HTML
  sample 11.1 ms locally with no gateway reads. This excludes client media
  time, and no live source or production latency guarantee is inferred.

## Release boundary

The owner requested UI approval before production deployment. Production and
the previously contained test web service were not started, changed or exposed.
After approval, configure the real GitHub OAuth App/runtime secrets and verify
HTTPS callback, sign-out, private caching, live upstream access and real data
latency on the authorized host before exposing the workspace. No provider,
source coverage, integration, production SLO or deployment passed from this
local preview.
