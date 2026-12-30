BEGIN;
ALTER TABLE collections
  ADD COLUMN original_document_id BIGINT,
  ADD COLUMN original_mime_type TEXT,
  ADD COLUMN original_stars BIGINT,
  ADD COLUMN original_observed_at TIMESTAMPTZ,
  ADD CONSTRAINT collections_original_complete CHECK (
    (original_document_id IS NULL AND original_mime_type IS NULL AND original_stars IS NULL AND original_observed_at IS NULL)
    OR (original_document_id IS NOT NULL AND original_document_id > 0
        AND original_mime_type IS NOT NULL AND original_mime_type IN ('application/x-tgsticker','image/webp','video/webm')
        AND original_stars IS NOT NULL AND original_stars > 0 AND original_observed_at IS NOT NULL)
  );
ALTER TABLE events DROP CONSTRAINT events_event_type_known;
ALTER TABLE events ADD CONSTRAINT events_event_type_known CHECK (event_type IN (
  'catalog.original_observed', 'catalog.collection_added', 'catalog.supply_changed', 'catalog.attributes_changed',
  'item.minted', 'item.owner_changed', 'item.custody_changed', 'item.crafted',
  'item.burned', 'item.fields_changed',
  'listing.created', 'listing.price_changed', 'listing.removed', 'sale.completed',
  'offer.created', 'offer.cancelled', 'offer.expired', 'offer.accepted',
  'auction.updated', 'auction.round_completed', 'auction.finished', 'name.state_changed',
  'media.updated', 'media.failed', 'system.coverage_gap_opened', 'system.coverage_gap_closed'
));
INSERT INTO schema_migrations (version) VALUES ('010_original_gifts');
COMMIT;
