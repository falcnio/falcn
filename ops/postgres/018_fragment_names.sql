-- What Fragment's public pages show about a name, kept and served by our API
-- (ADR 0043). Wallets here are public TON addresses; they are never joined to
-- Telegram accounts.
BEGIN;
CREATE TABLE fragment_names (
  kind SMALLINT NOT NULL CHECK (kind IN (1, 2)), -- as names: 1 username, 2 number
  value TEXT NOT NULL CHECK (value ~ '^[a-z0-9_]{1,32}$'),
  status TEXT NOT NULL CHECK (status IN ('available','auction','for_sale','sold','taken','unavailable')),
  price NUMERIC(38,0) CHECK (price >= 0), -- GRAM minor units
  ends_at TIMESTAMPTZ,
  sold_at TIMESTAMPTZ,
  resale BOOLEAN NOT NULL DEFAULT false,
  seen_at TIMESTAMPTZ NOT NULL,
  page JSONB,
  page_read_at TIMESTAMPTZ, -- also set when a read of the page failed
  PRIMARY KEY (kind, value),
  CHECK (page IS NULL OR page_read_at IS NOT NULL)
);
CREATE INDEX fragment_names_status_idx ON fragment_names (kind, status, value);
CREATE INDEX fragment_names_due_idx ON fragment_names (kind, page_read_at NULLS FIRST)
  WHERE status IN ('auction','for_sale','sold');

-- Bids, sales and offers accumulate: a page carries only its newest ten.
CREATE TABLE fragment_entries (
  kind SMALLINT NOT NULL,
  value TEXT NOT NULL,
  history SMALLINT NOT NULL CHECK (history IN (1, 2, 3)), -- bid, ownership, offer
  at TIMESTAMPTZ NOT NULL,
  wallet TEXT NOT NULL DEFAULT '',
  price NUMERIC(38,0) CHECK (price >= 0),
  transferred BOOLEAN NOT NULL DEFAULT false,
  wallet_name TEXT,
  first_seen_at TIMESTAMPTZ NOT NULL,
  UNIQUE NULLS NOT DISTINCT (kind, value, history, at, wallet, price),
  FOREIGN KEY (kind, value) REFERENCES fragment_names (kind, value) ON DELETE CASCADE
);
INSERT INTO schema_migrations (version) VALUES ('018_fragment_names');
COMMIT;
