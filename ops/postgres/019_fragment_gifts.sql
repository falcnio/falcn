-- What a gift's Fragment page showed when it was last read, and every ownership
-- change seen there (ADR 0045). Wallets here are public TON addresses; they are
-- never joined to Telegram accounts, and no Telegram username or name is held.
BEGIN;
CREATE TABLE fragment_gifts (
  slug TEXT PRIMARY KEY CHECK (slug ~ '^[a-z0-9]{1,64}-[1-9][0-9]{0,9}$'),
  page JSONB NOT NULL,
  read_at TIMESTAMPTZ NOT NULL
);

-- Changes accumulate: a page carries only its newest five.
CREATE TABLE fragment_gift_entries (
  slug TEXT NOT NULL REFERENCES fragment_gifts (slug) ON DELETE CASCADE,
  at TIMESTAMPTZ NOT NULL,
  position SMALLINT NOT NULL CHECK (position >= 0), -- among changes of one second, newest first
  wallet TEXT NOT NULL DEFAULT '',
  wallet_name TEXT CHECK (wallet_name ~ '\.ton$'), -- a .t.me domain is a Telegram username
  price NUMERIC(38,0) CHECK (price >= 0), -- GRAM minor units
  minted BOOLEAN NOT NULL DEFAULT false,
  transferred BOOLEAN NOT NULL DEFAULT false,
  first_seen_at TIMESTAMPTZ NOT NULL,
  UNIQUE NULLS NOT DISTINCT (slug, at, wallet, price)
);
INSERT INTO schema_migrations (version) VALUES ('019_fragment_gifts');
COMMIT;
