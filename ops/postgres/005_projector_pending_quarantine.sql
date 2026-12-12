-- Projector pending-owner observation and quarantine (plan sections 7.5,
-- 16.2). Forward-only, additive/nullable changes matching 003/004 style:
--   * items.pending_owner_*: the latest pending (unconfirmed) owner check
--     for an item, kept separate from the confirmed owner_* columns. All
--     three columns are nullable; NULL means "no pending check recorded",
--     never a fabricated owner. The projector (Lane 2) writes these names.
--   * projection_quarantine: one row per event the projector could not
--     apply, so poison events are recorded and skipped past instead of
--     wedging the checkpoint. event_id/seq identify the quarantined event.
--   * events_event_type_known: defence in depth for direct append_event
--     callers. Per-family payload validation lives in Go
--     (libs/eventstore validateTypedPayload, security H2) and is not
--     duplicated in SQL beyond this known-type list, which mirrors
--     events.KnownType in libs/events/events.go. Widening the known list
--     requires a new forward migration alongside the Go change.
BEGIN;
ALTER TABLE items ADD COLUMN pending_owner_kind INTEGER;
ALTER TABLE items ADD COLUMN pending_owner_wallet TEXT;
ALTER TABLE items ADD COLUMN pending_owner_checked_at TIMESTAMPTZ;
CREATE TABLE projection_quarantine (
  event_id TEXT PRIMARY KEY,
  seq BIGINT NOT NULL,
  reason TEXT NOT NULL,
  quarantined_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE events ADD CONSTRAINT events_event_type_known CHECK (event_type IN (
  'catalog.collection_added', 'catalog.supply_changed', 'catalog.attributes_changed',
  'item.minted', 'item.owner_changed', 'item.custody_changed', 'item.crafted',
  'item.burned', 'item.fields_changed',
  'listing.created', 'listing.price_changed', 'listing.removed', 'sale.completed',
  'offer.created', 'offer.cancelled', 'offer.expired', 'offer.accepted',
  'auction.updated', 'auction.round_completed', 'auction.finished', 'name.state_changed',
  'media.updated', 'media.failed', 'system.coverage_gap_opened', 'system.coverage_gap_closed'
));
INSERT INTO schema_migrations (version) VALUES ('005_projector_pending_quarantine');
COMMIT;
