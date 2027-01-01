-- How far each gift's history has been read from the chain (ADR 0046). The
-- changes themselves are events; this holds what a later read needs and what the
-- chain index said about the addresses, which can change. Wallets are public TON
-- addresses, never joined to Telegram accounts, and only a .ton domain is kept.
BEGIN;
CREATE TABLE gift_chain_reads (
  slug TEXT PRIMARY KEY CHECK (slug ~ '^[A-Za-z0-9]{1,64}-[1-9][0-9]{0,9}$'),
  nft_address TEXT NOT NULL CHECK (nft_address ~ '^-?[0-9]{1,3}:[0-9a-f]{64}$'),
  last_lt NUMERIC(20,0) NOT NULL CHECK (last_lt > 0),
  more BOOLEAN NOT NULL, -- the index had further transfers
  accounts JSONB NOT NULL CHECK (jsonb_typeof(accounts) = 'object'),
  read_at TIMESTAMPTZ NOT NULL
);
INSERT INTO schema_migrations (version) VALUES ('020_gift_chain_reads');
COMMIT;
