-- A refund for one charged service belongs to the original payment. Keep
-- both the service charge and its delivery observations intact.
ALTER TABLE lite_cash
 ADD COLUMN refund_hold_id bigint REFERENCES lite_entitlements,
 ADD COLUMN refund_review_id bigint REFERENCES lite_phone_reviews,
 ADD CONSTRAINT lite_refund_link CHECK (
  (refund_hold_id IS NULL AND refund_review_id IS NULL) OR
  (refund_of IS NOT NULL AND refund_hold_id IS NOT NULL AND refund_review_id IS NOT NULL)
 );
CREATE INDEX lite_cash_phone_refunds ON lite_cash(refund_hold_id) WHERE refund_hold_id IS NOT NULL;

-- Only orders with a directed refund need individual remaining balances.
CREATE TABLE lite_phone_balances (
 unit_id bigint PRIMARY KEY REFERENCES lite_units,
 remaining bigint NOT NULL CHECK(remaining>=0)
);
CREATE OR REPLACE VIEW lite_stock AS
 SELECT u.*,o.product,o.shop,o.merchant_id,o.currency,o.paid_at,o.merchant_order,
  CASE WHEN u.void_at IS NOT NULL THEN 'void' WHEN u.used_at IS NOT NULL THEN 'used'
       WHEN u.delivered_at IS NULL THEN 'pending' WHEN u.expires_at<=now() THEN 'expired'
       WHEN u.reserved_at IS NOT NULL THEN 'reserved' ELSE 'ready' END AS state,
  coalesce(b.remaining,CASE WHEN replacement_for IS NOT NULL THEN 0 ELSE trunc(o.net/o.quantity)+
    CASE WHEN u.ordinal<=mod(o.net,o.quantity) THEN 1 ELSE 0 END END) AS cost
 FROM lite_units u JOIN lite_order_summary o ON o.id=u.order_id
 LEFT JOIN lite_phone_balances b ON b.unit_id=u.id;

ALTER FUNCTION lite_buy(text,jsonb) RENAME TO lite_buy_order;
CREATE FUNCTION lite_buy(action text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 oid bigint;
 o lite_orders;
 hid bigint;
 h lite_entitlements;
 latest lite_phone_reviews;
 current_cost bigint;
 original_net bigint;
 refunded_amount bigint;
 refund_amount bigint;
 cid bigint;
 linked boolean;
BEGIN
 IF action<>'refund' THEN RETURN lite_buy_order(action,p); END IF;
 oid:=(p->>'order_id')::bigint;
 hid:=(p->>'hold_id')::bigint;
 SELECT * INTO o FROM lite_orders WHERE id=oid FOR UPDATE;
 IF hid IS NOT NULL AND o.product IS DISTINCT FROM 'phone' THEN
   RAISE EXCEPTION '请选择这份接码权益的原订单';
 END IF;
 IF o.product IS DISTINCT FROM 'phone' THEN RETURN lite_buy_order(action,p); END IF;
 SELECT net,refunded INTO original_net,refunded_amount FROM lite_order_summary WHERE id=oid;
 refund_amount:=(p->>'amount')::bigint;
 SELECT EXISTS(SELECT FROM lite_phone_balances b JOIN lite_units u ON u.id=b.unit_id WHERE u.order_id=oid) INTO linked;
 IF hid IS NOT NULL THEN
   SELECT e.* INTO h FROM lite_entitlements e JOIN lite_units u ON u.id=e.unit_id
    WHERE e.id=hid AND e.state='used' AND u.order_id=oid AND u.used_at IS NOT NULL
      AND e.job_id=(p->>'job_id')::bigint AND u.id=(p->>'unit_id')::bigint FOR UPDATE OF e;
   IF NOT FOUND THEN RAISE EXCEPTION '请核对接码任务、已扣费权益和原订单'; END IF;
   SELECT * INTO latest FROM lite_phone_reviews WHERE hold_id=hid ORDER BY id DESC LIMIT 1;
   IF latest.billing IS DISTINCT FROM 'used' OR latest.id IS DISTINCT FROM (p->>'previous_review')::bigint
      OR refunded_amount IS DISTINCT FROM (p->>'expected_refunded')::bigint THEN
     RAISE EXCEPTION '扣费或退款记录已变化，请刷新任务后核对';
   END IF;
   IF (p->>'at')::timestamptz IS NULL OR (p->>'at')::timestamptz <
     (SELECT date_trunc('second',min(occurred_at)) FROM lite_phone_reviews WHERE hold_id=hid AND billing='used') THEN
     RAISE EXCEPTION '退款时间不能早于这次扣费';
   END IF;
   IF NOT linked THEN
     INSERT INTO lite_phone_balances(unit_id,remaining)
       SELECT id,cost FROM lite_stock WHERE order_id=oid;
   END IF;
   SELECT remaining INTO STRICT current_cost FROM lite_phone_balances WHERE unit_id=h.unit_id;
   IF refund_amount IS NULL OR refund_amount<=0 OR refund_amount>current_cost THEN
     RAISE EXCEPTION '单次退款不能超过这份接码权益的剩余成本';
   END IF;
 END IF;
 PERFORM lite_buy_order(action,p);
 IF hid IS NOT NULL THEN
   UPDATE lite_cash SET refund_hold_id=h.id,refund_review_id=latest.id WHERE order_id=oid
     AND refund_of IS NOT NULL AND transaction_no=btrim(p->>'transaction_no') RETURNING id INTO STRICT cid;
   UPDATE lite_phone_balances SET remaining=remaining-refund_amount WHERE unit_id=h.unit_id;
   INSERT INTO lite_activity(scope,step,outcome,order_id,job_id,account_id,info)
     SELECT 'finance','phone_refund','ok',oid,h.job_id,u.account_id,
       jsonb_build_object('hold_id',h.id,'review_id',latest.id,'unit_id',u.id,'cash_id',cid,
         'amount',refund_amount,'currency',o.currency,'remaining_minor',current_cost-refund_amount)
     FROM lite_units u WHERE u.id=h.unit_id;
 ELSIF linked THEN
   -- A later order-wide credit is spread over remaining cost only. Integer
   -- differences of cumulative shares preserve every cent and all zeroes.
   WITH balances AS (
     SELECT b.unit_id,b.remaining,sum(b.remaining) OVER(ORDER BY u.ordinal) running
     FROM lite_phone_balances b JOIN lite_units u ON b.unit_id=u.id WHERE u.order_id=oid
   )
   UPDATE lite_phone_balances b SET remaining=x.remaining-
      (div(x.running*refund_amount,original_net)-div((x.running-x.remaining)*refund_amount,original_net))
   FROM balances x WHERE b.unit_id=x.unit_id;
 END IF;
 IF (hid IS NOT NULL OR linked) AND
   (SELECT sum(remaining) FROM lite_phone_balances b JOIN lite_units u ON u.id=b.unit_id WHERE u.order_id=oid)
       IS DISTINCT FROM original_net-refund_amount THEN
   RAISE EXCEPTION '接码单份净成本与原订单余额不一致，未登记退款';
 END IF;
 RETURN oid;
END;
$$;
