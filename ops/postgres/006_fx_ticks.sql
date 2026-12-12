-- FX ticks (plan sections 6.7, 7.3). Forward-only, additive (004/005 style).
-- One row is one observed FX rate for one currency at one instant. This is
-- the tick table behind USD derivation: listings.price_usd_micro is NULL
-- until a tick for the listing currency exists at or before the listing
-- event time and is still fresh at that time (libs/money ConvertToUsdMicro,
-- libs/projector listing application). Absence of a tick is unavailable,
-- never a fabricated zero or a guessed rate.
--
-- Rate semantics (libs/money/fx.go): usd_micro_per_unit is INTEGER USD
-- micro-dollars (10^-6 USD, plan 7.3) per ONE MAJOR unit of `currency`
-- (one whole GRAM or one whole STARS) -- NOT per minor unit. Conversion:
--   usd_micro = round_half_even(minor_units * usd_micro_per_unit / 10^scale)
-- with scale(GRAM)=9 provisional nano-units and scale(STARS)=0 (7.3).
-- The 38-digit NUMERIC bound mirrors money.Amount; a conversion whose
-- result exceeds 38 digits is unavailable, never wrapped or truncated.
-- `currency` stores canonical names only (GRAM, never the TON alias --
-- aliases are normalized at the Go boundary, libs/money ParseCurrency).
-- `source` names the feed that observed the tick so provenance and the
-- plan 6.7 median-of-feeds aggregation stay auditable; aggregation itself
-- is a live-feed concern and is not done in SQL.
BEGIN;
CREATE TABLE fx_ticks (
  currency TEXT NOT NULL CHECK (currency IN ('GRAM', 'STARS')),
  usd_micro_per_unit NUMERIC(38, 0) NOT NULL CHECK (usd_micro_per_unit > 0),
  observed_at TIMESTAMPTZ NOT NULL,
  source TEXT NOT NULL CHECK (length(source) > 0),
  PRIMARY KEY (currency, observed_at)
);
CREATE INDEX fx_ticks_currency_observed_idx ON fx_ticks (currency, observed_at DESC);
INSERT INTO schema_migrations (version) VALUES ('006_fx_ticks');
COMMIT;
