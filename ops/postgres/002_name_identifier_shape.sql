-- Canonical shape is not registration policy. Confirm issuance in the adapter.
-- Kept separate because 001 has already been applied on the test server.
BEGIN;
ALTER TABLE names DROP CONSTRAINT names_check1;
ALTER TABLE names ADD CONSTRAINT names_value_shape CHECK (
  (kind = 1 AND value ~ '^[a-z0-9_]{1,32}$') OR
  (kind = 2 AND value ~ '^888[0-9]+$' AND length(value) <= 32)
);
INSERT INTO schema_migrations (version) VALUES ('002_name_identifier_shape');
COMMIT;
