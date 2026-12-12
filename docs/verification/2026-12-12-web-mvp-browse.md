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

No deployment, capture/backfill, DB change, heavy benchmark or source trial
was performed for this slice. The prior audit's projection/freshness
defects remain tracked. This is a working MVP browsing slice, not a claim
of complete/live market coverage or production readiness. Localization,
advanced search/sort, full activity paging and richer product surfaces
remain follow-up work.
