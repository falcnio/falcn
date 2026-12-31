-- API keys for signed-in users. Only the SHA-256 of a key is kept (keys are
-- 256 random bits), with the GitHub account id that owns it. Usage is counted
-- per owner and day so that extra keys do not buy extra quota.
BEGIN;
CREATE TABLE api_keys (
  key_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  owner TEXT NOT NULL CHECK (owner ~ '^github:[1-9][0-9]{0,18}$'),
  name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 64),
  prefix TEXT NOT NULL CHECK (length(prefix) BETWEEN 6 AND 16),
  key_hash BYTEA NOT NULL UNIQUE CHECK (octet_length(key_hash) = 32),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  revoked_at TIMESTAMPTZ
);
CREATE INDEX api_keys_owner_idx ON api_keys (owner);
CREATE TABLE api_usage (
  owner TEXT NOT NULL,
  day DATE NOT NULL,
  requests BIGINT NOT NULL CHECK (requests >= 0),
  PRIMARY KEY (owner, day)
);
INSERT INTO schema_migrations (version) VALUES ('014_api_keys');
COMMIT;
