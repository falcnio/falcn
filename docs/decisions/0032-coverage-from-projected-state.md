# ADR 0032: Coverage served from projected state with nullable denominators

Status: accepted for the Phase 0/1 foundation.
Date: 2026-12-11. Plan: §6.9, §11, §13.5, §18, §20.2/§20.4.

`/v1/coverage` previously always returned 503 because no projection was
connected. The gateway now accepts `LOCHIN_DATABASE_URL`: when set and
reachable, `DBcoverageSource` serves coverage from projected
collections/items in one repeatable-read snapshot at the catalog-items
projector checkpoint (`Lochin-Index-Seq` = checkpoint seq, lag from
checkpoint `updated_at`). Without the env var, or when the database or
checkpoint is unavailable, coverage stays 503 — readiness is never claimed
from an unconnected process, and the foundation test expecting 503 without
a database is unchanged.

Nullability is end-to-end (ADR 0031): `coverage.Collection.Issued` is now
`*uint32`; a null denominator yields null issued/known/ratio/gap for that
collection, and totals are null unless every collection is complete.
Observed zero remains a complete denominator with null ratio. The OpenAPI
`Coverage`/`CollectionCoverage` schemas were updated to nullable
issued/known/gap_count; `collections` still always returns every projected
collection (deterministic `gift-<gift_id>` id fallback where the row has
no id yet).

Deferred: completeness-engine gap enumeration and incidents (§6.9),
reconcile timestamps, pagination over collections at universe scale
(`array_agg` of item numbers is MVP-scale), and any coverage claim beyond
projected state — supply backfill remains future ingestion work.
