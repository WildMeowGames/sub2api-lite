-- Market unit price, item sticker price, per-selection quote and confirmed
-- payment are separate facts. Quoted fees can have fractional minor units.
CREATE TABLE lite_order_quotes (
 order_id bigint PRIMARY KEY REFERENCES lite_orders,
 trace_id uuid NOT NULL, store_price bigint CHECK (store_price>0),
 quantity int NOT NULL CHECK (quantity BETWEEN 1 AND 10000), method text NOT NULL,
 subtotal bigint, total bigint CHECK (total>0), fee numeric(16,6) CHECK (fee>=0), buyer_fee boolean,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
ALTER TABLE lite_receipts ADD COLUMN payment_fee numeric(16,6)
 CHECK(payment_fee>=0 AND (amount IS NULL OR payment_fee*100<=amount));
ALTER TABLE lite_cash ADD COLUMN payment_fee numeric(16,6)
 CHECK(payment_fee IS NULL OR (payment_fee>=0 AND payment_fee*100<=amount AND refund_of IS NULL));

CREATE OR REPLACE FUNCTION lite_receipt(p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 o lite_orders;
 prev lite_receipts;
 cur lite_receipts;
BEGIN
 SELECT * INTO o FROM lite_orders WHERE id=(p->>'order_id')::bigint AND cancelled_at IS NULL FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION '订单不存在或已取消'; END IF;
 SELECT * INTO prev FROM lite_receipts WHERE order_id=o.id ORDER BY id DESC LIMIT 1;
 cur.order_id:=o.id;
 cur.merchant_order:=nullif(btrim(p->>'merchant_order'),'');
 IF cur.merchant_order IS NULL OR cur.merchant_order ~ '[[:cntrl:]]' THEN RAISE EXCEPTION '请填写商家订单号'; END IF;
 IF o.merchant_order IS NOT NULL AND o.merchant_order<>cur.merchant_order THEN
   RAISE EXCEPTION '当前批次已关联其他商家订单，请核对原单'; END IF;
 IF p->>'platform' IS DISTINCT FROM (SELECT platform FROM lite_merchants WHERE id=o.merchant_id)
    OR p->>'currency' IS DISTINCT FROM o.currency THEN RAISE EXCEPTION '回执来源或币种与当前批次不一致'; END IF;
 cur.currency:=o.currency;
 cur.payment_state:=coalesce(p->>'payment_state','unknown');
 cur.transaction_no:=nullif(btrim(p->>'transaction_no'),'');
 cur.method:=p->>'method';
 cur.amount:=(p->>'amount')::bigint;
 IF p->>'payment_fee' IS NOT NULL AND p->>'payment_fee' !~ '^[0-9]{1,10}([.][0-9]{1,6})?$' THEN
   RAISE EXCEPTION '请核对手续费，最多六位小数'; END IF;
 cur.payment_fee:=(p->>'payment_fee')::numeric;
 IF cur.payment_fee*100>cur.amount THEN RAISE EXCEPTION '手续费不能超过实付金额'; END IF;
 cur.quantity:=(p->>'quantity')::int;
 cur.delivered:=(p->>'delivered')::int;
 cur.paid_at:=(p->>'paid_at')::timestamptz;
 IF cur.paid_at>now()+interval '1 minute' OR cur.delivered>coalesce(cur.quantity,o.quantity) THEN
   RAISE EXCEPTION '请核对回执的付款时间和交付数量'; END IF;
 IF (to_jsonb(prev)-'id'-'recorded_at')=(to_jsonb(cur)-'id'-'recorded_at') THEN RETURN o.id; END IF;
 IF (p->>'previous')::bigint IS DISTINCT FROM prev.id THEN RAISE EXCEPTION '回执已更新，请刷新后核对'; END IF;
 IF prev.payment_state IN ('paid','refunded') AND cur.payment_state IN ('pending','unknown','closed')
    OR prev.payment_state='refunded' AND cur.payment_state<>'refunded'
   OR coalesce(cur.delivered,-1)<prev.delivered THEN RAISE EXCEPTION '旧回执不能覆盖已有付款或交付结果'; END IF;
 IF prev.transaction_no IS NOT NULL AND cur.transaction_no IS DISTINCT FROM prev.transaction_no
   OR prev.amount IS NOT NULL AND cur.amount IS NULL
   OR prev.payment_fee IS NOT NULL AND cur.payment_fee IS NULL
   OR prev.quantity IS NOT NULL AND cur.quantity IS NULL THEN RAISE EXCEPTION '请核对原交易号、实付及成交数量'; END IF;
 IF o.paid_at IS NOT NULL AND (cur.payment_state NOT IN ('paid','refunded') OR cur.quantity<>o.quantity OR
   EXISTS(SELECT FROM lite_cash WHERE order_id=o.id AND refund_of IS NULL AND
     (transaction_no<>cur.transaction_no OR amount<>cur.amount OR method<>cur.method OR payment_fee<>cur.payment_fee))) THEN
   RAISE EXCEPTION '回执与已核实流水不符，请核对原单'; END IF;
 UPDATE lite_orders SET merchant_order=cur.merchant_order WHERE id=o.id AND merchant_order IS NULL;
 INSERT INTO lite_receipts(order_id,merchant_order,payment_state,transaction_no,method,amount,currency,quantity,delivered,paid_at,payment_fee)
 VALUES(o.id,cur.merchant_order,cur.payment_state,cur.transaction_no,cur.method,cur.amount,cur.currency,cur.quantity,cur.delivered,cur.paid_at,cur.payment_fee);
 RETURN o.id;
END;
$$;

-- A local owner's explicit payment confirmation is separate from a receipt.
CREATE OR REPLACE FUNCTION lite_confirm_payment(p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 o lite_orders;
 receipt lite_receipts;
 qty int;
 method_new text;
 actual_fee numeric;
 planned bigint;
BEGIN
 SELECT * INTO o FROM lite_orders WHERE id=(p->>'order_id')::bigint AND cancelled_at IS NULL FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION '订单不存在或已取消'; END IF;
 SELECT * INTO receipt FROM lite_receipts WHERE order_id=o.id ORDER BY id DESC LIMIT 1;
 IF o.merchant_order IS NOT NULL AND o.merchant_order IS DISTINCT FROM btrim(p->>'merchant_order') THEN
   RAISE EXCEPTION '商家单号与原单不一致'; END IF;
 IF (p->>'receipt_id')::bigint IS DISTINCT FROM receipt.id THEN RAISE EXCEPTION '回执已更新，请重新核对'; END IF;
 qty:=coalesce((p->>'quantity')::int,o.quantity);
 method_new:=coalesce(p->>'method',o.method);
 IF p->>'payment_fee' IS NOT NULL AND p->>'payment_fee' !~ '^[0-9]{1,10}([.][0-9]{1,6})?$' THEN
    RAISE EXCEPTION '请核对手续费，最多六位小数'; END IF;
 actual_fee:=coalesce((p->>'payment_fee')::numeric,receipt.payment_fee);
 IF actual_fee*100>(p->>'amount')::bigint THEN RAISE EXCEPTION '手续费不能超过实付金额'; END IF;
 SELECT total INTO planned FROM lite_order_quotes WHERE order_id=o.id;
 IF receipt.id IS NOT NULL AND (receipt.payment_state IN ('closed','refunded')
   OR receipt.amount<>(p->>'amount')::bigint OR receipt.transaction_no<>btrim(p->>'transaction_no')
   OR receipt.quantity<>qty OR receipt.method<>method_new OR receipt.payment_fee<>actual_fee) THEN
   RAISE EXCEPTION '实付信息与回执不符，请先更新回执'; END IF;
 IF (qty<>o.quantity OR method_new<>o.method OR (p->>'amount')::numeric<>coalesce(planned,o.unit_price::numeric*o.quantity))
    AND NOT coalesce((p->>'accept_changes')::boolean,false) THEN RAISE EXCEPTION '成交信息有变化，请确认差异'; END IF;
 IF qty<>o.quantity OR method_new<>o.method THEN
   INSERT INTO lite_checkout_changes(order_id,quoted_quantity,preferred_method) VALUES(o.id,o.quantity,o.method);
   UPDATE lite_orders SET quantity=qty,method=method_new WHERE id=o.id;
 END IF;
 PERFORM lite_buy('pay',p);
 IF actual_fee IS NOT NULL THEN
    UPDATE lite_cash SET payment_fee=actual_fee WHERE order_id=o.id AND refund_of IS NULL;
 END IF;
 IF coalesce((p->>'confirm_delivery')::boolean,false) THEN
   IF receipt.delivered IS NULL OR receipt.delivered<1 OR receipt.delivered>qty OR receipt.payment_state<>'paid' THEN
      RAISE EXCEPTION '请先核对回执的付款状态和实际交付数量'; END IF;
   PERFORM lite_buy('deliver',jsonb_build_object('order_id',o.id,'quantity',receipt.delivered));
 END IF;
 RETURN o.id;
END;
$$;

-- Store the successful action atomically with its effects. A retried request
-- gets a separate replay entry without creating a second payment or delivery.
CREATE FUNCTION lite_run_command(request uuid,op text,p jsonb,area text) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 result_id bigint;
 original boolean;
 oid bigint;
BEGIN
 PERFORM set_config('lite.trace_id',request::text,true);
 result_id:=lite_command(request,op,p-'lookup_trace'-'store_estimate'-'store_price');
 original:=NOT EXISTS(SELECT FROM lite_activity WHERE trace_id=request::text AND step=op AND outcome='ok');
 IF op='order' AND original AND (p->>'store_price' IS NOT NULL OR p->'store_estimate'->>'total' IS NOT NULL) THEN
   INSERT INTO lite_order_quotes(order_id,store_price,quantity,method,total,fee,buyer_fee,subtotal,trace_id)
     VALUES(result_id,(p->>'store_price')::bigint,(p->>'quantity')::int,p->>'method',
        (p->'store_estimate'->>'total')::bigint,(p->'store_estimate'->>'fee')::numeric,
        (p->'store_estimate'->>'buyer_fee')::boolean,(p->'store_estimate'->>'subtotal')::bigint,
        (p->>'lookup_trace')::uuid);
 END IF;
 oid:=CASE WHEN op='order' THEN result_id ELSE (p->>'order_id')::bigint END;
 IF oid IS NULL AND p->>'unit_id' IS NOT NULL THEN
   SELECT order_id INTO oid FROM lite_units WHERE id=(p->>'unit_id')::bigint;
 END IF;
 IF oid IS NULL AND p->>'cash_id' IS NOT NULL THEN
   SELECT order_id INTO oid FROM lite_cash WHERE id=(p->>'cash_id')::bigint;
 END IF;
 INSERT INTO lite_activity(scope,step,outcome,account_id,order_id,job_id,info)
 VALUES(area,op,CASE WHEN original THEN 'ok' ELSE 'replay' END,(p->>'account_id')::bigint,oid,(p->>'job_id')::bigint,
    jsonb_strip_nulls(jsonb_build_object('result_id',result_id,
       'lookup_trace',CASE WHEN op='order' AND p->>'lookup_trace' ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
         AND EXISTS(SELECT FROM lite_activity WHERE trace_id=p->>'lookup_trace' AND scope='market') THEN p->>'lookup_trace' END,
       'quantity',(p->>'quantity')::bigint,
       'unit_id',(p->>'unit_id')::bigint,'hold_id',(p->>'hold_id')::bigint,'cash_id',(p->>'cash_id')::bigint,
       'receipt_id',(p->>'receipt_id')::bigint,'claim_id',(p->>'claim_id')::bigint,
       'duration_ms',round(extract(epoch FROM clock_timestamp()-statement_timestamp())*1000))));
 RETURN result_id;
END;
$$;

CREATE OR REPLACE FUNCTION lite_book_details() RETURNS jsonb LANGUAGE sql STABLE AS $$
 SELECT lite_books()||jsonb_build_object(
  'quotes',coalesce((SELECT jsonb_object_agg(order_id,q) FROM lite_order_quotes q),'{}'),
  'week',coalesce((SELECT jsonb_object_agg(unit_id,verdict) FROM lite_week_snapshots),'{}'),
  'receipts',coalesce((SELECT jsonb_agg(r ORDER BY id DESC) FROM lite_receipts r),'[]'),
  'checkout_changes',coalesce((SELECT jsonb_object_agg(order_id,c) FROM lite_checkout_changes c),'{}'),
  'holds',coalesce((SELECT jsonb_agg(e ORDER BY id DESC) FROM lite_entitlements e),'[]')
 )
$$;
