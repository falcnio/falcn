# ADR 0033: Phase 1 items API v0 over projected state

Status: accepted for the Phase 1 foundation.
Date: 2026-12-11. Plan: §9.3/§9.5 (subset), §11, Appendix A, §20.2 Phase 1.

Add `GET /v1/collections`, `GET /v1/collections/{id}` and
`GET /v1/items/{slug}` plus `GET /v1/items` URL-shorthand list (collection,
model, pattern, backdrop as exact/in lists; limit 1–200 default 50; keyset
cursor over (gift_id, num)) served from projected Postgres state behind a
new `ItemSource` interface. The Typesense adapter (ADR 0030 stopgap)
implements the same interface later without handler changes. Without a
configured database the routes return honest 503; unknown collections/items
return 404; unknown query parameters (including listing filters, which need
a listing projection that does not exist yet) return 400 rather than being
silently ignored. Slug lookup is exact and case-sensitive.

Responses expose only stored projection fields (Appendix A subset): no
listings, offers, media, value estimates or derived scores are fabricated.
Owner exposes kind and public wallet only — encrypted subject references
and Telegram peer ids never leave the database. Money fields that exist
(offer minimum) are decimal strings. `Lochin-Index-Seq` comes from the
catalog-items checkpoint when present.

Deferred: POST /v1/items:search filter DSL with facets/floors, batchGet,
history/prices/media endpoints, listing projection, Typesense adapter,
as_of time travel, and field selection. No migration change.
