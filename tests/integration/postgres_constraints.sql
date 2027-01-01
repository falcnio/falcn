-- Run on the dedicated test database after 001-005 are applied. Rolls back
-- all fixtures, including successes. The migrations themselves are tested
-- by application (see ops/check-foundation.sh / the migrate runner).
-- Event-sequence assertions are baseline-relative: this script must also
-- pass on the populated dedicated test database, where last_seq is not 0.
BEGIN;
DO $$
DECLARE
  model INTEGER;
  pattern INTEGER;
  backdrop INTEGER;
  wrong_model INTEGER;
  item INTEGER;
  baseline_seq BIGINT;
BEGIN
  INSERT INTO collections (gift_id,id,slug_prefix,title,issued,total) VALUES
    (1,'fixture','Fixture','Fixture',3,3), (2,'other','Other','Other',1,1);
  INSERT INTO attributes (gift_id,kind,name) VALUES (1,1,'Model') RETURNING attr_id INTO model;
  INSERT INTO attributes (gift_id,kind,name) VALUES (1,2,'Pattern') RETURNING attr_id INTO pattern;
  INSERT INTO attributes (gift_id,kind,name) VALUES (1,3,'Backdrop') RETURNING attr_id INTO backdrop;
  INSERT INTO attributes (gift_id,kind,name) VALUES (2,1,'Other') RETURNING attr_id INTO wrong_model;

  INSERT INTO items (gift_id,num,slug,model_id,pattern_id,backdrop_id,state,owner_kind,last_seq,checked_at,updated_at)
    VALUES (1,1,'Fixture-1',model,pattern,backdrop,1,3,1,now(),now()) RETURNING item_id INTO item;

  BEGIN
    UPDATE items SET slug = 'Other-1' WHERE item_id = item;
    RAISE EXCEPTION 'guessed collection prefix accepted';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    UPDATE items SET slug = 'Fixture-2' WHERE item_id = item;
    RAISE EXCEPTION 'mismatched slug number accepted';
  EXCEPTION WHEN check_violation THEN NULL;
  END;

  BEGIN
    UPDATE items SET model_id = wrong_model WHERE item_id = item;
    RAISE EXCEPTION 'cross-collection attribute was accepted';
  EXCEPTION WHEN foreign_key_violation THEN NULL;
  END;
  BEGIN
    UPDATE items SET model_id = pattern WHERE item_id = item;
    RAISE EXCEPTION 'pattern was accepted as model';
  EXCEPTION WHEN foreign_key_violation THEN NULL;
  END;
  BEGIN
    UPDATE items SET owner_wallet = 'wallet' WHERE item_id = item;
    RAISE EXCEPTION 'hidden owner leaked a wallet';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO attributes (gift_id,kind,name,rarity_permille,rarity_tier) VALUES (1,1,'Invalid rarity',20,2);
    RAISE EXCEPTION 'both rarity representations were accepted';
  EXCEPTION WHEN check_violation THEN NULL;
  END;

  INSERT INTO listings (item_id,market,currency,price_native,status,listed_at,price_changed_at,confirmed_at,source_event_id,last_seq)
    VALUES (item,1,2,9007199254740993,1,now(),now(),now(),repeat('a',64),2);
  IF (SELECT price_native FROM listings WHERE item_id = item) <> 9007199254740993 THEN
    RAISE EXCEPTION 'money lost precision';
  END IF;
  BEGIN
    INSERT INTO listings (item_id,market,currency,price_native,status,listed_at,price_changed_at,confirmed_at,source_event_id,last_seq)
      VALUES (item,1,2,1,1,now(),now(),now(),repeat('b',64),3);
    RAISE EXCEPTION 'duplicate active listing accepted';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
  BEGIN
    UPDATE listings SET price_native = 0 WHERE item_id = item;
    RAISE EXCEPTION 'zero-price listing accepted';
  EXCEPTION WHEN check_violation THEN NULL;
  END;

  -- 005 pending-owner columns: nullable at insert, round-trip an update,
  -- and return to NULL (NULL means no pending check recorded).
  IF (SELECT pending_owner_kind FROM items WHERE item_id = item) IS NOT NULL
     OR (SELECT pending_owner_wallet FROM items WHERE item_id = item) IS NOT NULL
     OR (SELECT pending_owner_checked_at FROM items WHERE item_id = item) IS NOT NULL THEN
    RAISE EXCEPTION 'pending owner columns were not NULL for a fresh item';
  END IF;
  UPDATE items SET pending_owner_kind = 2,
    pending_owner_wallet = '0:' || repeat('3',64),
    pending_owner_checked_at = now() WHERE item_id = item;
  IF (SELECT pending_owner_kind FROM items WHERE item_id = item) <> 2
     OR (SELECT pending_owner_wallet FROM items WHERE item_id = item) <> ('0:' || repeat('3',64))
     OR (SELECT pending_owner_checked_at IS NOT NULL FROM items WHERE item_id = item) = false THEN
    RAISE EXCEPTION 'pending owner columns did not round-trip';
  END IF;
  UPDATE items SET pending_owner_kind = NULL, pending_owner_wallet = NULL,
    pending_owner_checked_at = NULL WHERE item_id = item;
  IF (SELECT pending_owner_kind FROM items WHERE item_id = item) IS NOT NULL THEN
    RAISE EXCEPTION 'pending owner columns did not return to NULL';
  END IF;

  -- 005 projection_quarantine: insert gets the default timestamp, the
  -- primary key rejects a duplicate, and reason is NOT NULL. The final
  -- ROLLBACK removes this row like every other fixture.
  INSERT INTO projection_quarantine (event_id, seq, reason)
    VALUES (repeat('9',64), 424242, 'fixture: projector failure');
  IF (SELECT quarantined_at IS NOT NULL AND reason = 'fixture: projector failure'
        FROM projection_quarantine WHERE event_id = repeat('9',64)) = false THEN
    RAISE EXCEPTION 'quarantine row did not round-trip with default timestamp';
  END IF;
  BEGIN
    INSERT INTO projection_quarantine (event_id, seq, reason)
      VALUES (repeat('9',64), 424243, 'fixture: duplicate');
    RAISE EXCEPTION 'duplicate quarantine event_id accepted';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO projection_quarantine (event_id, seq, reason)
      VALUES (repeat('8',64), 424244, NULL);
    RAISE EXCEPTION 'quarantine row without reason accepted';
  EXCEPTION WHEN not_null_violation THEN NULL;
  END;

  -- Durable event log: 003_events append_event sequence/dedupe/supersedes.
  -- Direct SQL appends bypass the Go typed-payload precheck by design in
  -- this script; the 005 events_event_type_known CHECK still applies.
  SELECT last_seq INTO baseline_seq FROM event_sequence WHERE id;
  PERFORM append_event(repeat('c',64)::text,'item.owner_changed'::text,'gift'::text,now(),now(),'ton'::text,'pending'::text,1::smallint,NULL::text,'{"lt":"7"}'::jsonb);
  IF (SELECT last_seq FROM event_sequence WHERE id) <> baseline_seq + 1 THEN
    RAISE EXCEPTION 'first event did not allocate baseline_seq + 1';
  END IF;
  PERFORM append_event(repeat('c',64)::text,'item.owner_changed'::text,'gift'::text,now(),now(),'ton'::text,'pending'::text,1::smallint,NULL::text,'{"lt":"7"}'::jsonb);
  IF (SELECT last_seq FROM event_sequence WHERE id) <> baseline_seq + 1 THEN
    RAISE EXCEPTION 'exact redelivery consumed a sequence number';
  END IF;
  BEGIN
    PERFORM append_event(repeat('c',64)::text,'item.owner_changed'::text,'gift'::text,now(),now(),'ton'::text,'pending'::text,1::smallint,NULL::text,'{"lt":"8"}'::jsonb);
    RAISE EXCEPTION 'conflicting redelivery accepted';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
  BEGIN
    PERFORM append_event(repeat('d',64)::text,'item.owner_changed'::text,'gift'::text,now(),now(),'ton'::text,'final'::text,1::smallint,repeat('e',64)::text,'{"lt":"7"}'::jsonb);
    RAISE EXCEPTION 'superseding an unsequenced event accepted';
  EXCEPTION WHEN foreign_key_violation THEN NULL;
  END;
  PERFORM append_event(repeat('d',64)::text,'item.owner_changed'::text,'gift'::text,now(),now(),'ton'::text,'final'::text,1::smallint,repeat('c',64)::text,'{"lt":"7"}'::jsonb);
  IF (SELECT last_seq FROM event_sequence WHERE id) <> baseline_seq + 2 THEN
    RAISE EXCEPTION 'final event did not allocate baseline_seq + 2';
  END IF;
  BEGIN
    PERFORM append_event(repeat('f',64)::text,'item.owner_changed'::text,'gift'::text,now(),now(),'ton'::text,'final'::text,1::smallint,repeat('c',64)::text,'{"lt":"7"}'::jsonb);
    RAISE EXCEPTION 'second supersede of one pending event accepted';
  EXCEPTION WHEN foreign_key_violation THEN NULL;
  END;
  BEGIN
    PERFORM append_event(repeat('7',64)::text,'bogus.type'::text,'gift'::text,now(),now(),'ton'::text,'pending'::text,1::smallint,NULL::text,'{"lt":"7"}'::jsonb);
    RAISE EXCEPTION 'unknown event type accepted by append_event';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  IF (SELECT last_seq FROM event_sequence WHERE id) <> baseline_seq + 2 THEN
    RAISE EXCEPTION 'rejected append consumed a sequence number';
  END IF;
END $$;
-- FX accepts USDT without expanding native listing currencies.
INSERT INTO fx_ticks (currency, usd_micro_per_unit, observed_at, source, usd_exact)
VALUES ('USDT', 998835, now(), 'fx-constraint-test', '0.998835'),
       ('GRAM', 679707, now(), 'fx-constraint-test', '0.6797072175');
DO $$
BEGIN
  BEGIN
    UPDATE fx_ticks SET usd_exact='0.75' WHERE source='fx-constraint-test';
    RAISE EXCEPTION 'inconsistent decimal FX rate accepted';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;
DO $$
BEGIN
  BEGIN
    INSERT INTO fx_ticks (currency, usd_micro_per_unit, observed_at, source)
    VALUES ('USD', 1000000, now(), 'fx-constraint-test');
    RAISE EXCEPTION 'USD self-conversion tick accepted';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;
DO $$
BEGIN
  INSERT INTO fragment_names (kind, value, status, seen_at) VALUES (1, 'constraintname', 'auction', now());
  INSERT INTO fragment_entries (kind, value, history, at, wallet, price, first_seen_at)
    VALUES (1, 'constraintname', 1, '2027-01-01T00:00:00Z', 'w', NULL, now());
  BEGIN
    INSERT INTO fragment_entries (kind, value, history, at, wallet, price, first_seen_at)
      VALUES (1, 'constraintname', 1, '2027-01-01T00:00:00Z', 'w', NULL, now());
    RAISE EXCEPTION 'repeated Fragment entry accepted';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
  BEGIN
    UPDATE fragment_names SET status = 'owned' WHERE value = 'constraintname';
    RAISE EXCEPTION 'unknown Fragment status accepted';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;
DO $$
BEGIN
  INSERT INTO fragment_gifts (slug, page, read_at) VALUES ('constraintgift-1', '{}', now());
  INSERT INTO fragment_gift_entries (slug, at, position, wallet, price, first_seen_at)
    VALUES ('constraintgift-1', '2027-01-01T00:00:00Z', 0, 'w', NULL, now());
  BEGIN
    INSERT INTO fragment_gift_entries (slug, at, position, wallet, price, first_seen_at)
      VALUES ('constraintgift-1', '2027-01-01T00:00:00Z', 1, 'w', NULL, now());
    RAISE EXCEPTION 'repeated Fragment gift change accepted';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
  BEGIN
    UPDATE fragment_gift_entries SET wallet_name = 'someone.t.me' WHERE slug = 'constraintgift-1';
    RAISE EXCEPTION 'Telegram username stored beside a gift wallet';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO fragment_gifts (slug, page, read_at) VALUES ('Constraint Gift', '{}', now());
    RAISE EXCEPTION 'malformed gift slug accepted';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;
DO $$
BEGIN
  INSERT INTO gift_chain_reads (slug, nft_address, last_lt, more, accounts, read_at)
    VALUES ('ConstraintGift-1', '0:' || repeat('a', 64), 1, false, '{}', now());
  BEGIN
    UPDATE gift_chain_reads SET nft_address = 'EQnotraw' WHERE slug = 'ConstraintGift-1';
    RAISE EXCEPTION 'gift chain read accepted a non-raw address';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    UPDATE gift_chain_reads SET last_lt = 0 WHERE slug = 'ConstraintGift-1';
    RAISE EXCEPTION 'gift chain read accepted no position';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;
ROLLBACK;
