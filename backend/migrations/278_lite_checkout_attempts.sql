-- Persist the owner's hand-off to the shop before opening its page. A hand-off
-- is not a purchase, a payment confirmation, or a request to create an order.
CREATE TABLE lite_checkout_attempts (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 order_id bigint NOT NULL REFERENCES lite_orders,
 state text NOT NULL DEFAULT 'unconfirmed' CHECK(state IN ('unconfirmed','not_ordered','identified','paid')),
 started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 resolved_at timestamptz,
 CHECK((state='unconfirmed')=(resolved_at IS NULL))
);
CREATE INDEX lite_checkout_history ON lite_checkout_attempts(order_id,id DESC);
CREATE UNIQUE INDEX lite_checkout_open ON lite_checkout_attempts(order_id) WHERE state='unconfirmed';

CREATE FUNCTION lite_checkout(op text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 o lite_orders;
 latest lite_checkout_attempts;
BEGIN
 SELECT * INTO o FROM lite_orders WHERE id=(p->>'order_id')::bigint FOR UPDATE;
 IF NOT FOUND OR o.cancelled_at IS NOT NULL OR o.paid_at IS NOT NULL OR o.merchant_order IS NOT NULL
    OR o.url='' OR o.product='fee' THEN
   RAISE EXCEPTION '当前采购单不能再次前往结算，请刷新并核对原单';
 END IF;
 SELECT * INTO latest FROM lite_checkout_attempts WHERE order_id=o.id ORDER BY id DESC LIMIT 1;
 IF latest.id IS DISTINCT FROM (p->>'previous_checkout')::bigint THEN
   RAISE EXCEPTION '结算记录已变化，请刷新后查原单';
 END IF;
 IF op='checkout' AND (latest.id IS NULL OR latest.state='not_ordered') THEN
   INSERT INTO lite_checkout_attempts(order_id) VALUES(o.id);
 ELSIF op='reset_checkout' AND latest.state='unconfirmed' AND (p->>'checked_no_order')::boolean THEN
   UPDATE lite_checkout_attempts SET state='not_ordered',resolved_at=clock_timestamp() WHERE id=latest.id;
 ELSE
   RAISE EXCEPTION '请先向商家核实是否生成了订单，并核对支付账单';
 END IF;
 RETURN o.id;
END;
$$;

CREATE FUNCTION lite_finish_checkout() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.cancelled_at IS NOT NULL AND EXISTS(
   SELECT FROM lite_checkout_attempts WHERE order_id=NEW.id AND state='unconfirmed'
 ) THEN RAISE EXCEPTION '结算结果待核对，请先查原单或确认未下单'; END IF;
 IF NEW.merchant_order IS NOT NULL OR NEW.paid_at IS NOT NULL THEN
   UPDATE lite_checkout_attempts SET state=CASE WHEN NEW.paid_at IS NULL THEN 'identified' ELSE 'paid' END,
     resolved_at=clock_timestamp()
   WHERE order_id=NEW.id AND (state='unconfirmed' OR state='identified' AND NEW.paid_at IS NOT NULL);
 END IF;
 RETURN NULL;
END;
$$;
CREATE TRIGGER lite_finish_checkout_event AFTER UPDATE OF merchant_order,paid_at,cancelled_at ON lite_orders
 FOR EACH ROW EXECUTE FUNCTION lite_finish_checkout();

CREATE FUNCTION lite_log_checkout() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO lite_activity(scope,step,outcome,order_id,info)
 VALUES('purchase','checkout_state',CASE WHEN NEW.state='unconfirmed' THEN 'attention' ELSE 'ok' END,NEW.order_id,
   jsonb_strip_nulls(jsonb_build_object('checkout_id',NEW.id,'before',OLD.state,'after',NEW.state,
      'elapsed_ms',round(extract(epoch FROM NEW.resolved_at-NEW.started_at)*1000))));
 RETURN NULL;
END;
$$;
CREATE TRIGGER lite_checkout_event AFTER INSERT OR UPDATE OF state ON lite_checkout_attempts
 FOR EACH ROW EXECUTE FUNCTION lite_log_checkout();

CREATE OR REPLACE FUNCTION lite_command(request uuid,op text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 result_id bigint;
 fp bytea:=sha256(convert_to(p::text,'UTF8'));
BEGIN
 INSERT INTO lite_operations(request_id,action,fingerprint) VALUES(request,op,fp) ON CONFLICT DO NOTHING;
 IF NOT FOUND THEN
    SELECT result INTO result_id FROM lite_operations WHERE request_id=request AND action=op AND fingerprint=fp;
    IF NOT FOUND THEN RAISE EXCEPTION '请求内容变化，请刷新后重试'; END IF;
    RETURN result_id;
 END IF;
 IF op IN ('receipt','pay','deliver') THEN
    result_id:=lite_reconcile_order(op,p);
 ELSIF op IN ('checkout','reset_checkout') THEN
    result_id:=lite_checkout(op,p);
 ELSIF op IN ('order','cancel','replace','refund','allocate') THEN
    IF op='cancel' THEN
       PERFORM 1 FROM lite_orders WHERE id=(p->>'order_id')::bigint FOR UPDATE;
       IF (SELECT payment_state FROM lite_receipts WHERE order_id=(p->>'order_id')::bigint ORDER BY id DESC LIMIT 1)='paid' THEN
          RAISE EXCEPTION '回执显示已付款，请先核对原单'; END IF;
    END IF;
    result_id:=lite_buy(op,p);
 ELSIF op IN ('hold_phone','uncertain_phone','release_phone','spent_phone','review_phone') THEN
    result_id:=lite_entitlement(op,p);
 ELSIF op IN ('bind','consume','reserve','pause','resume','skip','retry','upstream_removed') THEN
    result_id:=lite_inventory(op,p);
 ELSIF op IN ('correct','rebind') THEN
    result_id:=lite_correct(op,p);
 ELSIF op IN ('voucher','claim','settle') THEN
    result_id:=lite_expense(op,p);
 ELSE RAISE EXCEPTION '未知操作';
 END IF;
 UPDATE lite_operations SET result=result_id WHERE request_id=request;
 RETURN result_id;
END;
$$;

CREATE OR REPLACE FUNCTION lite_book_details() RETURNS jsonb LANGUAGE sql STABLE AS $$
 SELECT lite_books()||jsonb_build_object(
  'checkouts',coalesce((SELECT jsonb_object_agg(c.order_id,c) FROM (
     SELECT DISTINCT ON (order_id) order_id,id,state,started_at,resolved_at
     FROM lite_checkout_attempts ORDER BY order_id,id DESC) c),'{}'),
  'quotes',coalesce((SELECT jsonb_object_agg(order_id,q) FROM lite_order_quotes q),'{}'),
  'week',coalesce((SELECT jsonb_object_agg(unit_id,verdict) FROM lite_week_snapshots),'{}'),
  'receipts',coalesce((SELECT jsonb_agg(r ORDER BY id DESC) FROM lite_receipts r),'[]'),
  'delivery_checks',coalesce((SELECT jsonb_object_agg(receipt_id,c) FROM lite_delivery_checks c),'{}'),
  'checkout_changes',coalesce((SELECT jsonb_object_agg(order_id,c) FROM lite_checkout_changes c),'{}'),
  'phone_reviews',coalesce((SELECT jsonb_agg(pr ORDER BY id DESC) FROM lite_phone_reviews pr),'[]'),
  'holds',coalesce((SELECT jsonb_agg(e ORDER BY id DESC) FROM lite_entitlements e),'[]')
 )
$$;
