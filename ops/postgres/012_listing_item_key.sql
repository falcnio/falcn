-- Price order breaks ties by (gift_id, num), which lived only on items. With
-- 25,418 active listings at one top price, "most expensive first" joined and
-- sorted all of them (9-13 s, 2026-12-31). Listings now carry their item's
-- key, set by the database, so an index delivers the full order.
--
-- Live-apply note: the UPDATE below rewrites every listing. On a live catalog
-- run the ADD COLUMN, function and trigger statements first, fill the columns
-- in small batches, VACUUM, and build the indexes CONCURRENTLY; then run the
-- migrate runner, which finds nothing left to do except drop the old index.
BEGIN;
ALTER TABLE listings
  ADD COLUMN IF NOT EXISTS gift_id BIGINT,
  ADD COLUMN IF NOT EXISTS num INTEGER;
CREATE OR REPLACE FUNCTION set_listing_item_key() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  SELECT gift_id, num INTO NEW.gift_id, NEW.num FROM items WHERE item_id = NEW.item_id;
  RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER listings_item_key BEFORE INSERT OR UPDATE OF item_id, gift_id, num ON listings
FOR EACH ROW EXECUTE FUNCTION set_listing_item_key();
UPDATE listings SET item_id = item_id WHERE gift_id IS NULL;
CREATE INDEX IF NOT EXISTS listings_price_asc_idx
  ON listings (currency, price_native, gift_id, num)
  WHERE status = 1;
CREATE INDEX IF NOT EXISTS listings_price_desc_idx
  ON listings (currency, price_native DESC, gift_id, num)
  WHERE status = 1;
DROP INDEX IF EXISTS listings_price_sort_idx;
INSERT INTO schema_migrations (version) VALUES ('012_listing_item_key');
COMMIT;
