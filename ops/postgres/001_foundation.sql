-- Phase 0 baseline, based on §7.5. Apply once to an empty PostgreSQL 16 DB.
-- Changes after the baseline must be new, forward-only migrations.
BEGIN;

CREATE TABLE schema_migrations (
  version TEXT PRIMARY KEY,
  applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- The application must envelope-encrypt identities using per-subject keys.
-- This table stores ciphertext and a key reference, never a key or plaintext.
-- Live ingestion is gated until encryption/deletion tests exist (ADR 0002).
CREATE TABLE private_subjects (
  subject_id UUID PRIMARY KEY,
  encrypted_identity BYTEA NOT NULL CHECK (octet_length(encrypted_identity) > 0),
  key_ref TEXT NOT NULL CHECK (length(key_ref) > 0),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE collections (
  gift_id BIGINT PRIMARY KEY CHECK (gift_id > 0),
  id TEXT NOT NULL UNIQUE CHECK (id ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
  slug_prefix TEXT NOT NULL UNIQUE CHECK (slug_prefix ~ '^[A-Za-z][A-Za-z0-9]*$'),
  title TEXT NOT NULL CHECK (length(title) > 0),
  issued INTEGER NOT NULL CHECK (issued >= 0),
  total INTEGER NOT NULL CHECK (total >= issued),
  ton_collection TEXT,
  upgrade_stars NUMERIC(38,0) CHECK (upgrade_stars >= 0),
  attributes_hash BIGINT,
  first_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  meta JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(meta) = 'object')
);

CREATE TABLE attributes (
  attr_id INTEGER GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  gift_id BIGINT NOT NULL REFERENCES collections,
  kind SMALLINT NOT NULL CHECK (kind IN (1,2,3)),
  name TEXT NOT NULL CHECK (length(name) > 0),
  backdrop_id INTEGER,
  rarity_permille INTEGER CHECK (rarity_permille BETWEEN 0 AND 1000),
  rarity_tier SMALLINT CHECK (rarity_tier BETWEEN 1 AND 4),
  empirical_permille REAL CHECK (empirical_permille BETWEEN 0 AND 1000),
  doc_id BIGINT,
  doc_sha256 BYTEA CHECK (octet_length(doc_sha256) = 32),
  colors JSONB,
  crafted_model BOOLEAN NOT NULL DEFAULT false,
  CHECK (num_nonnulls(rarity_permille,rarity_tier) <= 1),
  UNIQUE (gift_id,kind,name),
  UNIQUE (attr_id,gift_id,kind)
);

CREATE TABLE items (
  item_id INTEGER GENERATED ALWAYS AS IDENTITY UNIQUE,
  gift_id BIGINT NOT NULL REFERENCES collections,
  num INTEGER NOT NULL CHECK (num > 0),
  slug TEXT NOT NULL UNIQUE CHECK (slug ~ '^[A-Za-z][A-Za-z0-9]*-[1-9][0-9]*$' AND split_part(slug,'-',2) = num::text),
  tg_unique_id BIGINT,
  model_id INTEGER NOT NULL,
  pattern_id INTEGER NOT NULL,
  backdrop_id INTEGER NOT NULL,
  model_kind SMALLINT NOT NULL DEFAULT 1 CHECK (model_kind = 1),
  pattern_kind SMALLINT NOT NULL DEFAULT 2 CHECK (pattern_kind = 2),
  backdrop_kind SMALLINT NOT NULL DEFAULT 3 CHECK (backdrop_kind = 3),
  FOREIGN KEY (model_id,gift_id,model_kind) REFERENCES attributes (attr_id,gift_id,kind),
  FOREIGN KEY (pattern_id,gift_id,pattern_kind) REFERENCES attributes (attr_id,gift_id,kind),
  FOREIGN KEY (backdrop_id,gift_id,backdrop_kind) REFERENCES attributes (attr_id,gift_id,kind),
  state SMALLINT NOT NULL CHECK (state BETWEEN 1 AND 5),
  owner_kind SMALLINT NOT NULL CHECK (owner_kind BETWEEN 1 AND 3),
  owner_subject_ref UUID REFERENCES private_subjects,
  owner_wallet TEXT,
  host_subject_ref UUID REFERENCES private_subjects,
  nft_address TEXT UNIQUE,
  crafted BOOLEAN NOT NULL DEFAULT false,
  has_theme BOOLEAN NOT NULL DEFAULT false,
  offer_min_stars NUMERIC(38,0) CHECK (offer_min_stars >= 0),
  tg_value_usd_micro BIGINT CHECK (tg_value_usd_micro >= 0),
  num_class INTEGER NOT NULL DEFAULT 0 CHECK (num_class BETWEEN 0 AND 255),
  rarity_score REAL,
  rarity_rank INTEGER CHECK (rarity_rank > 0),
  minted_at TIMESTAMPTZ,
  last_seq BIGINT NOT NULL CHECK (last_seq > 0),
  checked_at TIMESTAMPTZ NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL,
  provenance JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(provenance) = 'object'),
  CHECK (
    (owner_kind = 1 AND owner_subject_ref IS NOT NULL AND owner_wallet IS NULL) OR
    (owner_kind = 2 AND owner_wallet IS NOT NULL AND owner_subject_ref IS NULL) OR
    (owner_kind = 3 AND owner_subject_ref IS NULL AND owner_wallet IS NULL)
  ),
  PRIMARY KEY (gift_id,num)
);
CREATE INDEX items_owner_subject_idx ON items (owner_subject_ref) WHERE owner_subject_ref IS NOT NULL;
CREATE INDEX items_owner_wallet_idx ON items (owner_wallet) WHERE owner_wallet IS NOT NULL;
CREATE INDEX items_checked_idx ON items (checked_at);

CREATE FUNCTION enforce_observed_slug_prefix() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.slug <> (SELECT slug_prefix || '-' || NEW.num::text FROM collections WHERE gift_id = NEW.gift_id) THEN
    RAISE EXCEPTION 'slug does not match the collection observed prefix' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER items_slug_prefix BEFORE INSERT OR UPDATE OF gift_id,num,slug ON items
FOR EACH ROW EXECUTE FUNCTION enforce_observed_slug_prefix();

CREATE TABLE listings (
  listing_id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  item_id INTEGER NOT NULL REFERENCES items (item_id),
  market SMALLINT NOT NULL CHECK (market > 0),
  currency SMALLINT NOT NULL CHECK (currency IN (1,2)),
  price_native NUMERIC(38,0) NOT NULL CHECK (price_native > 0),
  price_usd_micro BIGINT CHECK (price_usd_micro > 0),
  fee_bps INTEGER CHECK (fee_bps BETWEEN 0 AND 10000),
  status SMALLINT NOT NULL CHECK (status BETWEEN 1 AND 4),
  is_stale BOOLEAN NOT NULL DEFAULT false,
  listed_at TIMESTAMPTZ NOT NULL,
  price_changed_at TIMESTAMPTZ NOT NULL,
  confirmed_at TIMESTAMPTZ NOT NULL,
  source_event_id TEXT NOT NULL CHECK (source_event_id ~ '^[a-f0-9]{64}$'),
  last_seq BIGINT NOT NULL CHECK (last_seq > 0)
);
CREATE UNIQUE INDEX listings_active_uq ON listings (item_id,market) WHERE status = 1;
CREATE INDEX listings_price_idx ON listings (market,price_usd_micro) WHERE status = 1 AND price_usd_micro IS NOT NULL;

CREATE TABLE names (
  name_id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  kind SMALLINT NOT NULL CHECK (kind IN (1,2)),
  value TEXT NOT NULL,
  nft_address TEXT UNIQUE,
  state SMALLINT NOT NULL CHECK (state BETWEEN 1 AND 5),
  owner_wallet TEXT,
  price_native NUMERIC(38,0) CHECK (price_native > 0),
  currency SMALLINT CHECK (currency IN (1,2)),
  auction_ends_at TIMESTAMPTZ,
  features JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(features) = 'object'),
  last_seq BIGINT NOT NULL CHECK (last_seq > 0),
  updated_at TIMESTAMPTZ NOT NULL,
  CHECK ((price_native IS NULL) = (currency IS NULL)),
  CHECK ((kind = 1 AND value ~ '^[a-z][a-z0-9_]{0,31}$') OR (kind = 2 AND value ~ '^888[0-9]+$' AND length(value) <= 32)),
  UNIQUE (kind,value)
);

CREATE TABLE media_assets (
  asset_key TEXT PRIMARY KEY CHECK (asset_key ~ '^[a-f0-9]{64}$'),
  kind TEXT NOT NULL CHECK (kind IN ('poster','webp','webm','mp4','lottie','tgs','component')),
  size_px INTEGER CHECK (size_px IN (128,256,512)),
  bytes BIGINT NOT NULL CHECK (bytes > 0),
  sha256 BYTEA NOT NULL CHECK (octet_length(sha256) = 32),
  renderer_version TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL
);
CREATE TABLE item_media (
  item_id INTEGER PRIMARY KEY REFERENCES items (item_id),
  version INTEGER NOT NULL CHECK (version > 0),
  status SMALLINT NOT NULL CHECK (status BETWEEN 1 AND 4),
  manifest JSONB NOT NULL CHECK (jsonb_typeof(manifest) = 'object'),
  updated_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE projection_checkpoints (
  projection TEXT NOT NULL,
  version INTEGER NOT NULL CHECK (version > 0),
  partition_key TEXT NOT NULL,
  last_seq BIGINT NOT NULL CHECK (last_seq >= 0),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (projection,version,partition_key)
);

INSERT INTO schema_migrations (version) VALUES ('001_foundation');
COMMIT;
