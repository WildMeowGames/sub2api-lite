-- A first receipt can already show a refund. Record both wallet movements
-- atomically under the same original operation. No implicit receipt, stock
-- delivery or inferred refund amount is allowed.
CREATE OR REPLACE FUNCTION lite_confirm_planned_payment(p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 o lite_orders;
 receipt lite_receipts;
 qty int;
 method_new text;
 actual_fee numeric;
 planned bigint;
 adjustment jsonb:=p->'refund';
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
 IF receipt.id IS NOT NULL AND (receipt.payment_state='closed'
   OR receipt.amount<>(p->>'amount')::bigint OR receipt.transaction_no<>btrim(p->>'transaction_no')
   OR receipt.quantity<>qty OR receipt.method<>method_new OR receipt.payment_fee<>actual_fee) THEN
   RAISE EXCEPTION '实付信息与回执不符，请先更新回执'; END IF;
 IF (qty<>o.quantity OR method_new<>o.method OR (p->>'amount')::numeric<>coalesce(planned,o.unit_price::numeric*o.quantity))
    AND NOT coalesce((p->>'accept_changes')::boolean,false) THEN RAISE EXCEPTION '成交信息有变化，请确认差异'; END IF;
 IF receipt.payment_state='refunded' THEN
    IF jsonb_typeof(adjustment) IS DISTINCT FROM 'object' OR (adjustment->>'confirmed')::boolean IS DISTINCT FROM true
       OR nullif(btrim(adjustment->>'transaction_no'),'') IS NULL
       OR btrim(adjustment->>'transaction_no')=btrim(p->>'transaction_no')
       OR (adjustment->>'amount')::bigint IS NULL OR (adjustment->>'amount')::bigint<=0
       OR (adjustment->>'amount')::bigint>(p->>'amount')::bigint
       OR nullif(p->>'at','') IS NULL OR nullif(adjustment->>'at','') IS NULL
       OR (adjustment->>'at')::timestamptz<(p->>'at')::timestamptz THEN
      RAISE EXCEPTION '请同时核对原付款和退款账单，分别填写交易号、金额和时间';
    END IF;
 ELSIF adjustment IS NOT NULL THEN
    RAISE EXCEPTION '回执未显示已退款，请先核对原单';
 END IF;
 IF qty<>o.quantity OR method_new<>o.method THEN
   INSERT INTO lite_checkout_changes(order_id,quoted_quantity,preferred_method) VALUES(o.id,o.quantity,o.method);
   UPDATE lite_orders SET quantity=qty,method=method_new WHERE id=o.id;
 END IF;
 PERFORM lite_buy('pay',p);
 IF actual_fee IS NOT NULL THEN
    UPDATE lite_cash SET payment_fee=actual_fee WHERE order_id=o.id AND refund_of IS NULL;
 END IF;
 IF adjustment IS NOT NULL THEN
    PERFORM lite_buy('refund',jsonb_build_object('order_id',o.id,'transaction_no',adjustment->>'transaction_no',
      'amount',adjustment->>'amount','at',adjustment->>'at','voucher',coalesce(adjustment->>'voucher','')));
 END IF;
 RETURN o.id;
END;
$$;

CREATE FUNCTION lite_check_cancellation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (SELECT payment_state FROM lite_receipts WHERE order_id=NEW.id ORDER BY id DESC LIMIT 1)='refunded' THEN
   RAISE EXCEPTION '回执显示已退款，请核对原付款和退款账单';
 END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER lite_cancel_after_refund BEFORE UPDATE OF cancelled_at ON lite_orders
 FOR EACH ROW WHEN (NEW.cancelled_at IS NOT NULL AND OLD.cancelled_at IS NULL)
 EXECUTE FUNCTION lite_check_cancellation();
