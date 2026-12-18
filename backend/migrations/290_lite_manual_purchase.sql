-- Manual purchases are entered after payment. No merchant session is needed.
DROP FUNCTION lite_book_details();
DROP FUNCTION lite_start_cashier(uuid,jsonb);
DROP FUNCTION lite_finish_cashier(uuid,text,text,boolean);
DROP FUNCTION lite_observe_cashier(bigint,text,jsonb);
DROP VIEW lite_pending_cashiers;
DROP TABLE lite_cashiers;
DROP TABLE lite_market_lookups;
DELETE FROM settings WHERE key = 'lite_purchase_profile';

-- A wallet reference is optional for a manual entry. Never synthesize one.
ALTER TABLE lite_cash ADD COLUMN manual_entry boolean NOT NULL DEFAULT false,
 ALTER COLUMN transaction_no DROP NOT NULL,
 ADD CONSTRAINT lite_payment_reference CHECK (transaction_no IS NOT NULL OR (manual_entry AND refund_of IS NULL));

-- Keep the per-unit contents out of the ledger, logs, CSV and normal list responses.
CREATE TABLE lite_delivery_items (
 unit_id bigint PRIMARY KEY REFERENCES lite_units ON DELETE CASCADE,
 fingerprint text NOT NULL UNIQUE CHECK (fingerprint ~ '^[0-9a-f]{64}$'),
 sealed text NOT NULL CHECK (sealed <> '')
);

CREATE FUNCTION lite_book_details() RETURNS jsonb LANGUAGE sql STABLE AS $$
 SELECT lite_book_before_cashier() || jsonb_build_object('delivery_units',
   coalesce((SELECT jsonb_object_agg(unit_id,true) FROM lite_delivery_items),'{}'))
$$;

CREATE FUNCTION lite_record_purchase(req uuid, p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 oid bigint;
 cid bigint;
 qty integer := (p->>'quantity')::int;
 paid bigint := (p->>'amount')::bigint;
 at_time timestamptz := coalesce((p->>'at')::timestamptz,now());
 items integer := jsonb_array_length(p->'sealed');
 -- Only stable metadata and ordered fingerprints participate in replay checks.
 fp bytea := sha256(convert_to((p-'sealed')::text,'UTF8'));
BEGIN
 PERFORM set_config('lite.trace_id',req::text,true);
 INSERT INTO lite_operations(request_id,action,fingerprint) VALUES(req,'record_purchase',fp)
 ON CONFLICT DO NOTHING;
 IF NOT FOUND THEN
   SELECT result INTO oid FROM lite_operations WHERE request_id=req AND action='record_purchase' AND fingerprint=fp;
   IF oid IS NULL THEN RAISE EXCEPTION '这次登记已提交，内容有变化，请先查看我的采购'; END IF;
   INSERT INTO lite_activity(scope,step,outcome,order_id) VALUES('purchase','record_purchase','replay',oid);
   RETURN oid;
 END IF;
 IF qty IS NULL OR qty NOT BETWEEN 1 AND 10000 OR paid IS NULL OR paid NOT BETWEEN 1 AND 999999999999
    OR p->>'product' NOT IN ('account','phone','fee') OR at_time>now()+interval '1 minute'
    OR items IS NULL OR items NOT IN (0,qty) OR jsonb_array_length(p->'fingerprints') IS DISTINCT FROM items
    OR (p->>'product'='fee' AND (qty<>1 OR items<>0)) THEN
   RAISE EXCEPTION '请核对实付金额、购买时间和交付份数';
 END IF;
 oid:=lite_buy('order',p);
 UPDATE lite_orders SET paid_at=at_time,merchant_order=nullif(btrim(p->>'merchant_order'),'') WHERE id=oid;
 INSERT INTO lite_cash(order_id,transaction_no,method,amount,payment_fee,payer,payee,operator_name,project,occurred_at,manual_entry)
 VALUES(oid,nullif(btrim(p->>'transaction_no'),''),p->>'method',paid,(p->>'payment_fee')::numeric,
   p->>'payer',p->>'shop',p->>'operator_name',coalesce(p->>'project',''),at_time,true)
 RETURNING id INTO cid;
 IF p->>'product'<>'fee' THEN
   INSERT INTO lite_units(order_id,ordinal,delivered_at) SELECT oid,n,at_time FROM generate_series(1,qty) n;
   IF items>0 THEN
     INSERT INTO lite_delivery_items(unit_id,fingerprint,sealed)
     SELECT id,p->'fingerprints'->>(ordinal-1),p->'sealed'->>(ordinal-1) FROM lite_units WHERE order_id=oid;
   END IF;
   INSERT INTO lite_activity(scope,step,outcome,order_id,info) VALUES('inventory','deliver','ok',oid,
      jsonb_build_object('quantity',qty,'delivered',qty,'lines',items));
 END IF;
 UPDATE lite_operations SET result=oid WHERE request_id=req;
 INSERT INTO lite_activity(scope,step,outcome,order_id,info) VALUES('purchase','record_purchase','ok',oid,
   jsonb_build_object('cash_id',cid,'quantity',qty,'amount',paid,'currency',p->>'currency',
   'duration_ms',round(extract(epoch FROM clock_timestamp()-statement_timestamp())*1000)));
 RETURN oid;
END;
$$;
