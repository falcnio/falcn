-- Read-path indexes for the projected catalog (live EXPLAIN diagnosis
-- 2026-12-29 on the test server): collections counts/floors and search
-- facet queries were seq-scanning listings (258 MB, mostly uncached with
-- the default 128 MB shared_buffers) on every page load, and index-only
-- scans were defeated by stale visibility (listings carried ~15% dead
-- tuples). Forward-only, additive:
--
-- * listings_floors_idx: covering index for the floors window query
--   (per-gift floors probe listings by item_id and need currency/market/
--   price_native without heap fetches).
-- * items_gift_{model,pattern,backdrop}_idx: search where-leaves filter
--   items by (gift_id, attribute_id) through the attributes join; the
--   PK (gift_id, num) alone forces scanning every item of a gift.
-- * More sensitive autovacuum on the two hot tables so the visibility
--   map stays fresh and index-only scans keep working under projector
--   churn (price/state updates).
--
-- Live-apply note: build these CONCURRENTLY outside the migration
-- runner first (CREATE INDEX CONCURRENTLY cannot run inside the
-- runner's transaction), e.g.
--   CREATE INDEX CONCURRENTLY IF NOT EXISTS listings_floors_idx
--     ON listings (item_id, currency, market, price_native)
--     WHERE status = 1 AND NOT is_stale;
-- then run the migrate runner: the IF NOT EXISTS statements below
-- no-op on the live database and create the indexes normally on fresh
-- databases (CI/disposable).
BEGIN;
CREATE INDEX IF NOT EXISTS listings_floors_idx
  ON listings (item_id, currency, market, price_native)
  WHERE status = 1 AND NOT is_stale;
CREATE INDEX IF NOT EXISTS items_gift_model_idx
  ON items (gift_id, model_id);
CREATE INDEX IF NOT EXISTS items_gift_pattern_idx
  ON items (gift_id, pattern_id);
CREATE INDEX IF NOT EXISTS items_gift_backdrop_idx
  ON items (gift_id, backdrop_id);
ALTER TABLE listings SET (
  autovacuum_vacuum_scale_factor = 0.02,
  autovacuum_analyze_scale_factor = 0.02
);
ALTER TABLE items SET (
  autovacuum_vacuum_scale_factor = 0.02,
  autovacuum_analyze_scale_factor = 0.02
);
INSERT INTO schema_migrations (version) VALUES ('009_db_read_indexes');
COMMIT;
