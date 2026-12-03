-- Run on the dedicated test database after 001_foundation.sql. Rolls back all
-- fixtures, including successes. The migration itself is tested by application.
BEGIN;
DO $$
DECLARE
  model INTEGER;
  pattern INTEGER;
  backdrop INTEGER;
  wrong_model INTEGER;
  item INTEGER;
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
END $$;
ROLLBACK;
