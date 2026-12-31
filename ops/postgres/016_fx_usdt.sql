-- USDT is a quote currency for FX only. Native gift listings keep their existing domain.
BEGIN;
ALTER TABLE fx_ticks DROP CONSTRAINT fx_ticks_currency_check,
  ADD CONSTRAINT fx_ticks_currency_check CHECK (currency IN ('GRAM', 'STARS', 'USDT'));
INSERT INTO schema_migrations (version) VALUES ('016_fx_usdt');
COMMIT;
