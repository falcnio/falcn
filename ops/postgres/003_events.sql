-- Durable canonical event log (plan section 7.7). Forward-only migration.
-- append_event mirrors libs/events.Sequencer semantics inside one transaction:
-- lock the sequence row, deduplicate or reject conflicts, validate the
-- supersedes link, then allocate the next gapless sequence and insert.
BEGIN;

CREATE TABLE events (
  seq              BIGINT PRIMARY KEY,
  event_id         TEXT NOT NULL UNIQUE CHECK (event_id ~ '^[a-f0-9]{64}$'),
  event_type       TEXT NOT NULL,
  asset_type       TEXT NOT NULL CHECK (asset_type IN ('gift','username','number')),
  event_time       TIMESTAMPTZ NOT NULL,
  ingested_at      TIMESTAMPTZ NOT NULL CHECK (ingested_at >= event_time),
  source           TEXT NOT NULL CHECK (length(source) > 0),
  finality         TEXT NOT NULL CHECK (finality IN ('pending','final')),
  schema_version   SMALLINT NOT NULL CHECK (schema_version = 1),
  supersedes       TEXT REFERENCES events(event_id),
  payload          JSONB NOT NULL CHECK (jsonb_typeof(payload) = 'object'),
  CHECK (supersedes IS NULL OR supersedes <> event_id),
  CHECK (supersedes IS NULL OR finality = 'final')
);
CREATE INDEX events_asset_time_idx ON events (asset_type, event_time, seq);
CREATE INDEX events_supersedes_idx ON events (supersedes) WHERE supersedes IS NOT NULL;

CREATE TABLE event_sequence (
  id       BOOLEAN PRIMARY KEY DEFAULT true,
  last_seq BIGINT NOT NULL CHECK (last_seq >= 0),
  CHECK (id)
);
INSERT INTO event_sequence (id, last_seq) VALUES (true, 0);

CREATE FUNCTION append_event(
  p_event_id TEXT,
  p_event_type TEXT,
  p_asset_type TEXT,
  p_event_time TIMESTAMPTZ,
  p_ingested_at TIMESTAMPTZ,
  p_source TEXT,
  p_finality TEXT,
  p_schema_version SMALLINT,
  p_supersedes TEXT,
  p_payload JSONB
) RETURNS TABLE (seq BIGINT, deduped BOOLEAN)
LANGUAGE plpgsql AS $$
DECLARE
  existing events%ROWTYPE;
  new_seq BIGINT;
BEGIN
  -- Serialize appends on the single sequence row; checks below then see a
  -- stable snapshot of committed events plus this transaction's writes.
  PERFORM last_seq FROM event_sequence WHERE id FOR UPDATE;

  SELECT * INTO existing FROM events WHERE event_id = p_event_id;
  IF FOUND THEN
    IF existing.event_type = p_event_type
       AND existing.asset_type = p_asset_type
       AND existing.finality = p_finality
       AND existing.schema_version = p_schema_version
       AND existing.source = p_source
       AND existing.supersedes IS NOT DISTINCT FROM p_supersedes
       AND existing.payload = p_payload THEN
      RETURN QUERY SELECT existing.seq, true;
      RETURN;
    END IF;
    RAISE EXCEPTION 'event id redelivered with different facts' USING ERRCODE = '23505';
  END IF;

  IF p_supersedes IS NOT NULL THEN
    SELECT * INTO existing FROM events WHERE event_id = p_supersedes;
    IF NOT FOUND THEN
      RAISE EXCEPTION 'supersedes references an unsequenced event' USING ERRCODE = '23503';
    END IF;
    IF existing.finality <> 'pending' THEN
      RAISE EXCEPTION 'only a pending event can be superseded' USING ERRCODE = '23503';
    END IF;
    IF EXISTS (SELECT 1 FROM events WHERE supersedes = p_supersedes) THEN
      RAISE EXCEPTION 'pending event already superseded' USING ERRCODE = '23503';
    END IF;
  END IF;

  UPDATE event_sequence SET last_seq = last_seq + 1 WHERE id RETURNING last_seq INTO new_seq;
  INSERT INTO events (seq, event_id, event_type, asset_type, event_time, ingested_at,
                      source, finality, schema_version, supersedes, payload)
  VALUES (new_seq, p_event_id, p_event_type, p_asset_type, p_event_time, p_ingested_at,
          p_source, p_finality, p_schema_version, p_supersedes, p_payload);
  RETURN QUERY SELECT new_seq, false;
END $$;

INSERT INTO schema_migrations (version) VALUES ('003_events');
COMMIT;
