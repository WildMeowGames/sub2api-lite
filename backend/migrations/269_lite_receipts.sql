-- Receipt observations can arrive before a payment is reconciled. They never
-- create cash, grant inventory, or store a whole vendor page.
CREATE TABLE lite_receipts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id bigint NOT NULL REFERENCES lite_orders,
    merchant_order text NOT NULL CHECK(length(merchant_order) BETWEEN 1 AND 128),
    payment_state text NOT NULL CHECK(payment_state IN ('unknown','pending','paid','closed','refunded')),
    transaction_no text CHECK(length(transaction_no) BETWEEN 1 AND 128),
    method text CHECK(method IN ('wechat','alipay','other')),
    amount bigint CHECK(amount BETWEEN 1 AND 999999999999),
    currency text NOT NULL CHECK(currency IN ('CNY','USD','HKD','EUR')),
    quantity int CHECK(quantity BETWEEN 1 AND 10000),
    delivered int CHECK(delivered BETWEEN 0 AND 10000 AND delivered<=quantity),
    paid_at timestamptz,
    recorded_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX lite_receipts_order ON lite_receipts(order_id,id DESC);
CREATE TABLE lite_checkout_changes (
    order_id bigint PRIMARY KEY REFERENCES lite_orders,
    quoted_quantity int NOT NULL, preferred_method text NOT NULL, changed_at timestamptz NOT NULL DEFAULT now()
);

CREATE FUNCTION lite_receipt(p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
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
   OR prev.quantity IS NOT NULL AND cur.quantity IS NULL THEN RAISE EXCEPTION '请核对原交易号、实付及成交数量'; END IF;
 IF o.paid_at IS NOT NULL AND (cur.payment_state NOT IN ('paid','refunded') OR cur.quantity<>o.quantity OR
   EXISTS(SELECT FROM lite_cash WHERE order_id=o.id AND refund_of IS NULL AND
     (transaction_no<>cur.transaction_no OR amount<>cur.amount OR method<>cur.method))) THEN
   RAISE EXCEPTION '回执与已核实流水不符，请核对原单'; END IF;
 UPDATE lite_orders SET merchant_order=cur.merchant_order WHERE id=o.id AND merchant_order IS NULL;
 INSERT INTO lite_receipts(order_id,merchant_order,payment_state,transaction_no,method,amount,currency,quantity,delivered,paid_at)
 VALUES(o.id,cur.merchant_order,cur.payment_state,cur.transaction_no,cur.method,cur.amount,cur.currency,cur.quantity,cur.delivered,cur.paid_at);
 RETURN o.id;
END;
$$;

-- A local owner's explicit payment confirmation is separate from a receipt.
CREATE FUNCTION lite_confirm_payment(p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 o lite_orders;
 receipt lite_receipts;
 qty int;
 method_new text;
BEGIN
 SELECT * INTO o FROM lite_orders WHERE id=(p->>'order_id')::bigint AND cancelled_at IS NULL FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION '订单不存在或已取消'; END IF;
 SELECT * INTO receipt FROM lite_receipts WHERE order_id=o.id ORDER BY id DESC LIMIT 1;
 IF o.merchant_order IS NOT NULL AND o.merchant_order IS DISTINCT FROM btrim(p->>'merchant_order') THEN
   RAISE EXCEPTION '商家单号与原单不一致'; END IF;
 IF (p->>'receipt_id')::bigint IS DISTINCT FROM receipt.id THEN RAISE EXCEPTION '回执已更新，请重新核对'; END IF;
 qty:=coalesce((p->>'quantity')::int,o.quantity);
 method_new:=coalesce(p->>'method',o.method);
 IF receipt.id IS NOT NULL AND (receipt.payment_state IN ('closed','refunded')
   OR receipt.amount<>(p->>'amount')::bigint OR receipt.transaction_no<>btrim(p->>'transaction_no')
   OR receipt.quantity<>qty OR receipt.method<>method_new) THEN
   RAISE EXCEPTION '实付信息与回执不符，请先更新回执'; END IF;
 IF (qty<>o.quantity OR method_new<>o.method OR (p->>'amount')::numeric<>o.unit_price::numeric*o.quantity)
    AND NOT coalesce((p->>'accept_changes')::boolean,false) THEN RAISE EXCEPTION '成交信息有变化，请确认差异'; END IF;
 IF qty<>o.quantity OR method_new<>o.method THEN
   INSERT INTO lite_checkout_changes(order_id,quoted_quantity,preferred_method) VALUES(o.id,o.quantity,o.method);
   UPDATE lite_orders SET quantity=qty,method=method_new WHERE id=o.id;
 END IF;
 PERFORM lite_buy('pay',p);
 IF coalesce((p->>'confirm_delivery')::boolean,false) THEN
   IF receipt.delivered IS NULL OR receipt.delivered<1 OR receipt.delivered>qty OR receipt.payment_state<>'paid' THEN
      RAISE EXCEPTION '请先核对回执的付款状态和实际交付数量'; END IF;
   PERFORM lite_buy('deliver',jsonb_build_object('order_id',o.id,'quantity',receipt.delivered));
 END IF;
 RETURN o.id;
END;
$$;
