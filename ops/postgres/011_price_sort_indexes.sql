-- Price-sorted search read every item's cheapest listing before ordering
-- (15-18 s on the live catalog, 2026-12-31). These indexes let a broad price
-- sort read listings in price order and stop at the page limit.
--
-- Live-apply note: build the indexes CONCURRENTLY first (as for 009), then run
-- the migrate runner; the IF NOT EXISTS statements below no-op there.
BEGIN;
CREATE INDEX IF NOT EXISTS listings_price_sort_idx
  ON listings (currency, price_native, item_id)
  WHERE status = 1;
CREATE INDEX IF NOT EXISTS listings_usd_sort_idx
  ON listings (price_usd_micro, item_id)
  WHERE status = 1 AND price_usd_micro IS NOT NULL;
INSERT INTO schema_migrations (version) VALUES ('011_price_sort_indexes');
COMMIT;
