-- Order pages may show an amount still due, or a total without payment
-- confirmation. Neither field is a money movement or proof of delivery.
ALTER TABLE lite_receipts ADD COLUMN page_amount bigint CHECK (page_amount BETWEEN 0 AND 999999999999);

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
 cur.page_amount:=coalesce((p->>'page_amount')::bigint,prev.page_amount);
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
 INSERT INTO lite_receipts(order_id,merchant_order,payment_state,transaction_no,method,amount,currency,quantity,delivered,paid_at,payment_fee,page_amount)
 VALUES(o.id,cur.merchant_order,cur.payment_state,cur.transaction_no,cur.method,cur.amount,cur.currency,cur.quantity,cur.delivered,cur.paid_at,cur.payment_fee,cur.page_amount);
 RETURN o.id;
END;
$$;
