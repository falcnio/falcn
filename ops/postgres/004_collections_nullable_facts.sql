-- Observed catalog facts can be unavailable (null), never fabricated as zero
-- or invented titles/prefixes (plan sections 6.2, 7.3). The 001 baseline made
-- these columns NOT NULL before the projector existed; the event projector
-- (ADR 0031) fills id/slug_prefix/title/issued/total only as events observe
-- them. Existing CHECKs stay: NULL comparisons pass, present values must
-- still satisfy shape/range constraints.
BEGIN;
ALTER TABLE collections ALTER COLUMN id DROP NOT NULL;
ALTER TABLE collections ALTER COLUMN slug_prefix DROP NOT NULL;
ALTER TABLE collections ALTER COLUMN title DROP NOT NULL;
ALTER TABLE collections ALTER COLUMN issued DROP NOT NULL;
ALTER TABLE collections ALTER COLUMN total DROP NOT NULL;
INSERT INTO schema_migrations (version) VALUES ('004_collections_nullable_facts');
COMMIT;
