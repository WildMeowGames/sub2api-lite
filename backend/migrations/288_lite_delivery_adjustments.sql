-- A wallet credit can be a discount or a shortage. Only the owner's
-- explicit count changes how many undelivered units the shop still owes.
CREATE TABLE lite_delivery_adjustments (
 order_id bigint PRIMARY KEY REFERENCES lite_orders,
 quantity integer NOT NULL CHECK(quantity BETWEEN 0 AND 10000),
 revision integer NOT NULL CHECK(revision>0),
 cash_id bigint NOT NULL REFERENCES lite_cash,
 checked_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE OR REPLACE VIEW lite_order_summary AS
 SELECT o.*,m.external_id,m.platform,coalesce(u.delivered,0) AS delivered,coalesce(u.used,0) AS used,
   c.id AS payment_id,c.amount AS paid,coalesce(f.refunded,0) AS refunded,c.amount-coalesce(f.refunded,0) AS net,
   CASE WHEN o.cancelled_at IS NOT NULL THEN 'cancelled' WHEN c.id IS NULL THEN 'pending'
      WHEN f.refunded=c.amount THEN 'refunded'
      WHEN d.quantity>0 AND u.delivered+d.quantity>=o.quantity THEN 'delivery_closed'
      WHEN o.product='fee' OR u.delivered>=o.quantity THEN 'delivered'
      WHEN u.delivered>0 THEN 'partial' ELSE 'paid' END AS status,
   coalesce(d.quantity,0) AS cancelled_delivery,coalesce(d.revision,0) AS delivery_revision
 FROM lite_orders o JOIN lite_merchants m ON m.id=o.merchant_id
 LEFT JOIN lite_delivery_adjustments d ON d.order_id=o.id
 LEFT JOIN lite_cash c ON c.order_id=o.id AND c.refund_of IS NULL
 LEFT JOIN (SELECT refund_of,sum(amount) AS refunded FROM lite_cash GROUP BY refund_of) f ON f.refund_of=c.id
 LEFT JOIN (SELECT order_id,count(delivered_at) FILTER (WHERE replacement_for IS NULL) AS delivered,
    count(used_at) AS used FROM lite_units GROUP BY order_id) u ON u.order_id=o.id;

CREATE OR REPLACE VIEW lite_stock AS
 SELECT u.*,o.product,o.shop,o.merchant_id,o.currency,o.paid_at,o.merchant_order,
  CASE WHEN o.product='phone' AND u.used_at IS NOT NULL THEN 'used'
       WHEN u.delivered_at IS NULL AND u.ordinal>o.quantity-o.cancelled_delivery THEN 'returned'
       WHEN u.void_at IS NOT NULL THEN 'void' WHEN u.used_at IS NOT NULL THEN 'used'
       WHEN u.delivered_at IS NULL THEN 'pending' WHEN u.expires_at<=now() THEN 'expired'
       WHEN u.reserved_at IS NOT NULL THEN 'reserved' ELSE 'ready' END AS state,
  CASE WHEN u.replacement_for IS NOT NULL OR u.ordinal>o.quantity-o.cancelled_delivery THEN 0
    ELSE coalesce(b.remaining,trunc(o.net/(o.quantity-o.cancelled_delivery))+
      CASE WHEN u.ordinal<=mod(o.net,o.quantity-o.cancelled_delivery) THEN 1 ELSE 0 END)
  END AS cost
 FROM lite_units u JOIN lite_order_summary o ON o.id=u.order_id
 LEFT JOIN lite_phone_balances b ON b.unit_id=u.id;

CREATE FUNCTION lite_review_delivery(p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 oid bigint:=(p->>'order_id')::bigint;
 num integer:=(p->>'quantity')::integer;
 o lite_order_summary;
 credit bigint;
 due integer;
BEGIN
 PERFORM id FROM lite_orders WHERE id=oid FOR UPDATE;
 SELECT * INTO o FROM lite_order_summary WHERE id=oid;
 SELECT max(id) INTO credit FROM lite_cash WHERE order_id=oid AND refund_of IS NOT NULL AND refund_hold_id IS NULL;
 IF credit IS NULL OR o.product='fee' OR o.net<=0 OR o.cancelled_at IS NOT NULL THEN
   RAISE EXCEPTION '请先核对整单退款流水和未交付数量';
 END IF;
 IF o.delivery_revision IS DISTINCT FROM (p->>'previous_revision')::integer OR
    o.delivered IS DISTINCT FROM (p->>'expected_delivered')::integer OR
    o.refunded IS DISTINCT FROM (p->>'expected_refunded')::bigint OR
    (SELECT max(id) FROM lite_receipts WHERE order_id=oid) IS DISTINCT FROM (p->>'expected_receipt')::bigint THEN
   RAISE EXCEPTION '交付、回执或退款已变化，请刷新订单后重新核对';
 END IF;
 IF (p->>'confirmed')::boolean IS DISTINCT FROM true OR num IS NULL OR num<0 OR num>o.quantity-o.delivered THEN
   RAISE EXCEPTION '请确认商家不再交付的累计份数，不能超过尚未入库的数量';
 END IF;
 IF num=o.cancelled_delivery AND o.delivery_revision>0 AND
    EXISTS(SELECT FROM lite_delivery_adjustments WHERE order_id=oid AND cash_id=credit) THEN RETURN oid; END IF;
 due:=o.quantity-num;

 -- Original units are delivered in ordinal order. Reopening a shortage
 -- restores only pending rows. Delivered items and replacements are immutable.
 UPDATE lite_units SET void_at=CASE WHEN ordinal>due THEN clock_timestamp() END
 WHERE order_id=oid AND replacement_for IS NULL AND delivered_at IS NULL AND used_at IS NULL
    AND reserved_at IS NULL AND (void_at IS NOT NULL)<>(ordinal>due);
 IF (SELECT count(*) FROM lite_units WHERE order_id=oid AND replacement_for IS NULL AND delivered_at IS NULL AND void_at IS NOT NULL)<>num THEN
   RAISE EXCEPTION '库存状态已变化，未调整交付数量';
 END IF;
 INSERT INTO lite_delivery_adjustments(order_id,quantity,revision,cash_id) VALUES(oid,num,o.delivery_revision+1,credit)
   ON CONFLICT(order_id) DO UPDATE SET quantity=excluded.quantity,revision=excluded.revision,
      cash_id=excluded.cash_id,checked_at=clock_timestamp();

 -- Preserve each directed service credit. Rebalance only the other shares.
 -- With no eligible shares the residual stays on the order, never on a
 -- fully credited service. Keep its backing balance for future refunds.
 IF o.product='phone' THEN
   WITH pool AS (
     SELECT b.unit_id,b.remaining,u.ordinal FROM lite_phone_balances b JOIN lite_units u ON u.id=b.unit_id
     WHERE u.order_id=oid AND NOT EXISTS(
       SELECT FROM lite_entitlements e JOIN lite_cash f ON f.refund_hold_id=e.id WHERE e.unit_id=u.id)
   ), parts AS (
     SELECT unit_id,ordinal,sum(remaining) OVER() total,
       count(*) FILTER(WHERE ordinal<=due) OVER() eligible,row_number() OVER(ORDER BY ordinal) pos FROM pool
   )
   UPDATE lite_phone_balances b SET remaining=CASE WHEN x.ordinal>due THEN 0 ELSE
      div(x.total,x.eligible)+CASE WHEN x.pos<=mod(x.total,x.eligible) THEN 1 ELSE 0 END END
   FROM parts x WHERE x.unit_id=b.unit_id AND x.eligible>0;
 END IF;

 INSERT INTO lite_activity(scope,step,outcome,order_id,info) VALUES('inventory','delivery_adjustment','ok',oid,
   jsonb_build_object('cash_id',credit,'previous_quantity',o.cancelled_delivery,'quantity',num,
     'due_quantity',due,'delivered',o.delivered,'revision',o.delivery_revision+1,
     'refunded_minor',o.refunded,'currency',o.currency));
 RETURN oid;
END;
$$;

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
 IF op='review_delivery' THEN
    result_id:=lite_review_delivery(p);
 ELSIF op IN ('receipt','pay','deliver') THEN
    IF (op='deliver' OR op='receipt' AND (p->>'confirm_delivery')::boolean) AND p ? 'expected_delivery_revision' THEN
      PERFORM id FROM lite_orders WHERE id=(p->>'order_id')::bigint FOR UPDATE;
      IF (p->>'expected_delivery_revision')::integer IS DISTINCT FROM
         (SELECT delivery_revision FROM lite_order_summary WHERE id=(p->>'order_id')::bigint) THEN
        RAISE EXCEPTION '退款后的待交付数量已变化，请重新核对';
      END IF;
    END IF;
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
