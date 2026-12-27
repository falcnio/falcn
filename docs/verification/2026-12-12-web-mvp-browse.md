# Gift-browsing MVP slice — 2026-12-12

Owner direction: defer long-running/load-heavy work and ship the MVP.
Delivery scope: [`docs/mvp-scope.md`](../mvp-scope.md). Relevant plan
sections reread before/after this piece: §§11.1, 19.1, 20.2 and 20.5.
Original requirements remain; their full coverage/load gates are deferred,
not marked passed.

## Delivered

- Searchable SSR collection catalog, 200 per page with next-cursor link
  (all current 151 fit), populated collections first, sampled-listing
  filter, exact case-preserving item-slug shortcut.
- Poster gallery using the existing batch media API; media stays directly
  hotlinked. Explicit load-more replaces the broken automatic loading
  effect and virtualized grid for this MVP slice. Failed reads show a
  retry button; filter navigation remounts/cancels the previous grid.
- Attribute-floor display and existing URL filters retained. Recorded
  item activity uses the existing history API (first 20 events); imported
  `item.minted` observations are labeled “Item observed”. No raw payloads
  or identities are rendered by the activity view.
- Bounded same-origin proxy replaces the broad rewrite, forwarding only
  GET `/v1/items` and POST `/v1/media:resolve`. Server-only key injection,
  runtime base URL, 64-KiB POST bound, ten-second timeout, no redirects.
  These are transport aliases for existing OpenAPI routes, not a new
  domain API. No key is exposed to the browser.
- Saved-data notice replaces unsupported freshness promises. Exact
  decimal prices group whole digits only, preserving fractional precision.

## Verification executed locally

- `npm run typecheck` — exit 0.
- `npm run build` — exit 0; optimized compilation 58 s. Catalog,
  collections, items and bounded backend handler render on demand.
- `npm run smoke -- --serve` — PASS. Synthetic loopback API requires a
  fake key; checked catalog entry 151, search, model filter, poster batch,
  activity, `1,234.123456789 GRAM`, authenticated next-page reads/media,
  no key in HTML, proxy path 404 and oversized-body 413. No live sources.
- Browser: loaded 100 → 200 → 205 items; final button disappears. Model A
  navigation selected the URL filter and showed items 1/3/5. Injected one
  cursor 503: retained 100 rows and showed the retry message; retry reached
  all 103 filtered items with message/button removed. Catalog search gave
  one matching collection. Item view showed exact decimal money and
  recorded activity. Synthetic preview and fixture processes then stopped.
- `go vet ./...`, `go test -count=1 ./...` — exit 0. Go source untouched.
- Pinned-venv real HTTP/OpenAPI Python suite — 264 tests, OK (one
  Windows/POSIX skip). These are local-checkout results; the separately
  documented server adapter/test mismatch is not declared fixed.

## Limits

The local verification preceded the deployment below. No capture/backfill,
DB change, heavy benchmark or source trial was performed. The prior audit's projection/freshness
defects remain tracked. This is a working MVP browsing slice, not a claim
of complete/live market coverage or production readiness. Localization,
advanced search/sort, full activity paging and richer product surfaces
remain follow-up work.

## Test deployment

The owner requested a GitHub PR and a testable deployment. At 18:56 UTC
on 2026-12-12, [the test site](https://lochin.trqsh.uz/) switched to
the web application from [draft PR #33](https://github.com/lochin-app/lochin/pull/33),
based on the existing web PR #32. Plan §§15.1, 15.3 and 19.1 reviewed.

- GitHub PR head fetched via `refs/pull/33/head` and checked against
  `355bcd4405317c96f4aa1affdfbd3ee4ec22e1af`. Only the allow-listed
  `web/` tree (`c656eee7275df643435071c0ffcc21f98c5e0f14`) was archived.
  Verified archive SHA-256
  `9893f0703a9dbf24be8f60624791075740c8ac4522a9b310b25eb8e963248024`
  on the test server and checked all 30 source blobs against Git.
- GitHub Actions [push](https://github.com/lochin-app/lochin/actions/runs/49012625426)
  and [PR](https://github.com/lochin-app/lochin/actions/runs/49012630120)
  each passed the Ubuntu and Windows checks, platform and PostgreSQL
  integration. The web build and deployment were run separately over
  verified SSH. No server credentials were added to GitHub.
- Built the Docker image on the dedicated test host. Image ID
  `sha256:d6cdf0b3ebca8147522fd71a3813b26274820ec98b50f2e5ea46f0f04846253d`
  carries the source revision label. Used the existing isolated
  `lochin-testing_default` network and gateway. Only the non-root web
  container was replaced on `127.0.0.1:3000`. Previous stopped container
  `lochin-web-before-355bcd4` and source `.web-releases/before-355bcd4/web`
  were retained. Removed the temporary loopback candidate on port 13000.
- The immediate candidate request hit a startup reset. After readiness,
  the pre-rendered coverage page initially showed unavailable until the
  60-second cache revalidated against the gateway. Warmed it and verified
  all 151 data rows before accepting the serving container.
- Candidate, serving loopback and public HTTPS passed content checks for
  151 collections, 50 with sampled listings, Chill Flame search and an
  exact slug shortcut, 100 poster tags, a second non-overlapping page of
  100 items with 100 media references, 40 Spaceship matches, a STARS
  price and recorded activity on `ChillFlame-62`, coverage and a 404 on
  the unapproved proxy path. This verifies references, not availability
  of every external image. The test host retains its existing backend
  and saved data, including the limitations in the live-state audit.
