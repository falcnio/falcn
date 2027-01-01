-- GRAM price order reads each listing's GRAM price, which a dual-currency
-- listing carries second. These indexes let a broad GRAM sort read listings in
-- price order, as 012 does for the main price.
--
-- Live-apply note: build the indexes CONCURRENTLY first (as for 009), then run
-- the migrate runner; the IF NOT EXISTS statements below no-op there.
BEGIN;
CREATE INDEX IF NOT EXISTS listings_gram_price_asc_idx
  ON listings ((CASE WHEN currency=2 THEN price_native ELSE price_native_2 END), gift_id, num)
  WHERE status = 1 AND (currency=2 OR currency_2=2);
CREATE INDEX IF NOT EXISTS listings_gram_price_desc_idx
  ON listings ((CASE WHEN currency=2 THEN price_native ELSE price_native_2 END) DESC, gift_id, num)
  WHERE status = 1 AND (currency=2 OR currency_2=2);
INSERT INTO schema_migrations (version) VALUES ('021_gram_price_indexes');
COMMIT;
