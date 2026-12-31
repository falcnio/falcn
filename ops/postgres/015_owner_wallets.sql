-- Public names TonAPI reports for holder addresses (projected from
-- item.owner_changed, cleared by a rebuild) and when each collection's holders
-- were last compared with the chain (written by the sweep, operational).
BEGIN;
CREATE TABLE wallet_labels (
  wallet TEXT PRIMARY KEY,
  label TEXT CHECK (length(label) BETWEEN 1 AND 128),
  is_wallet BOOLEAN NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL
);
CREATE TABLE owner_sweeps (
  gift_id BIGINT PRIMARY KEY CHECK (gift_id > 0),
  completed_at TIMESTAMPTZ NOT NULL
);
INSERT INTO schema_migrations (version) VALUES ('015_owner_wallets');
COMMIT;
