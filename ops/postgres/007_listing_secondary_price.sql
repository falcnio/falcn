-- Dual-currency Telegram listings (owner direction 2026-12-13, ADR 0042
-- follow-up). One gift can be priced in both STARS and GRAM at once
-- (resell_amount carries both entries); it stays ONE listing row per
-- (item_id, market) — listings_active_uq is unchanged. The primary
-- price keeps the existing currency/price_native columns; the second
-- observed price lives in the nullable *_2 pair. Amounts are exact
-- integer minor units in NUMERIC(38,0) (GRAM in nanotons); no floats.
-- Both columns are NULL together or set together, with a distinct
-- currency. Forward-only, additive.
BEGIN;
ALTER TABLE listings ADD COLUMN currency_2 SMALLINT CHECK (currency_2 IN (1,2));
ALTER TABLE listings ADD COLUMN price_native_2 NUMERIC(38,0) CHECK (price_native_2 > 0);
ALTER TABLE listings ADD COLUMN price_usd_micro_2 BIGINT CHECK (price_usd_micro_2 > 0);
ALTER TABLE listings ADD CONSTRAINT listings_secondary_pair
  CHECK ((currency_2 IS NULL) = (price_native_2 IS NULL));
ALTER TABLE listings ADD CONSTRAINT listings_secondary_distinct
  CHECK (currency_2 IS NULL OR currency_2 <> currency);
INSERT INTO schema_migrations (version) VALUES ('007_listing_secondary_price');
COMMIT;
