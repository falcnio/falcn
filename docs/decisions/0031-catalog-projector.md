# ADR 0031: Catalog/item projector and nullable observed collection facts

Status: accepted for the Phase 0/1 foundation.
Date: 2026-12-11. Plan: §5.3, §7.5, §8.2, §8.6, §18, §20.2/§20.4.

Migration `004_collections_nullable_facts` drops NOT NULL on
`collections.id/slug_prefix/title/issued/total`. Observed catalog facts can
be unavailable and must stay null rather than fabricated zero or guessed
titles/prefixes; present values still satisfy the 001 shape/range checks.

`libs/projector` applies durable events to current state in one transaction
per batch together with its `projection_checkpoints` row (catalog-items v1),
so crash replay is idempotent and the checkpoint never claims unapplied
work. This version projects `catalog.collection_added` (stub row with
deterministic `gift-<gift_id>` id, title as observed/null),
`catalog.supply_changed` (issued/total as observed, including nulls), and
`item.minted` (observed slug prefix fills `slug_prefix`, attributes upserted
by kind/name, item inserted hidden-owner in-Telegram state with the mint
event's sequence). `item.owner_changed` updates the item only when the
payload carries both slug and wallet; transfer-only observations without a
slug mapping are skipped, never guessed. Other families are skipped and
advance the checkpoint as processed-but-not-projected.

Deferred: listings/offers/sales/auctions/names/media projections (payload
families pending), ClickHouse/Redpanda/index projections, shadow projector
versions (§8.6), batched streaming beyond limit-based batches, and live
wiring. No public route changes.
