-- Item history reads events by payload slug. Without an index it scanned the
-- whole log (6.8M rows) and hit the 5 s query limit, so gift pages showed
-- "Activity is unavailable" (2026-12-31).
--
-- Live-apply note: build the index CONCURRENTLY first (as for 009), then run
-- the migrate runner; the IF NOT EXISTS statement below no-ops there.
BEGIN;
CREATE INDEX IF NOT EXISTS events_slug_seq_idx
  ON events ((payload->>'slug'), seq)
  WHERE payload->>'slug' IS NOT NULL;
INSERT INTO schema_migrations (version) VALUES ('013_event_slug_history');
COMMIT;
