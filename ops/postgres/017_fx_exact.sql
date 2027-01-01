-- Preserve the unrounded spot midpoint alongside the legacy microdollar rate.
-- Existing observations retain the precision at which they were recorded.
BEGIN;
ALTER TABLE fx_ticks ADD COLUMN usd_exact TEXT CHECK (
  usd_exact ~ '^[0-9]{1,38}([.][0-9]{1,40})?$' AND usd_exact::numeric > 0
  AND abs(usd_exact::numeric * 1000000 - usd_micro_per_unit) <= 0.5
);
INSERT INTO schema_migrations (version) VALUES ('017_fx_exact');
COMMIT;
