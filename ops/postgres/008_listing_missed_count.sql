-- Consecutive-miss tracking for full sweeps (owner direction 2026-12-13).
-- A listing not seen in a complete, error-free collection sweep gets
-- missed_count incremented (via a price_changed refresh event carrying
-- the absolute count); the second consecutive miss deactivates it via
-- listing.removed. Any sighting resets the count to 0 through the same
-- event path. Forward-only, additive; existing rows start at 0.
BEGIN;
ALTER TABLE listings ADD COLUMN missed_count SMALLINT NOT NULL DEFAULT 0
  CHECK (missed_count >= 0 AND missed_count < 100);
INSERT INTO schema_migrations (version) VALUES ('008_listing_missed_count');
COMMIT;
