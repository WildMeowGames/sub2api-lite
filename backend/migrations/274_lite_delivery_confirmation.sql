-- A received count is cumulative and belongs to one exact receipt. Recording
-- the owner's confirmation is independent of reconciling the payment. Either
-- event may arrive first, including on opposite sides of a process restart.
CREATE TABLE lite_delivery_checks (
 receipt_id bigint PRIMARY KEY REFERENCES lite_receipts,
 order_id bigint NOT NULL REFERENCES lite_orders,
 target int NOT NULL CHECK (target BETWEEN 1 AND 10000),
 state text NOT NULL CHECK (state IN ('waiting','applied','superseded','withdrawn')),
 revision int NOT NULL DEFAULT 1,
 added int NOT NULL DEFAULT 0 CHECK (added BETWEEN 0 AND target),
 confirmed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 resolved_at timestamptz
);
CREATE UNIQUE INDEX lite_delivery_waiting ON lite_delivery_checks(order_id) WHERE state='waiting';

CREATE FUNCTION lite_log_delivery_check() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO lite_activity(scope,step,outcome,order_id,info)
 VALUES('inventory','delivery_check',CASE WHEN NEW.state='waiting' THEN 'started'
     WHEN NEW.state='superseded' THEN 'attention' ELSE 'ok' END,NEW.order_id,
    jsonb_strip_nulls(jsonb_build_object('receipt_id',NEW.receipt_id,'before',OLD.state,'after',NEW.state,'revision',NEW.revision,
      'delivery_target',NEW.target,'quantity',CASE WHEN NEW.state='applied' THEN NEW.added END)));
 RETURN NULL;
END;
$$;
CREATE TRIGGER lite_delivery_check_event AFTER INSERT OR UPDATE ON lite_delivery_checks
 FOR EACH ROW EXECUTE FUNCTION lite_log_delivery_check();

-- Apply only the missing original units. Replacement units do not count toward
-- the delivered quantity of the original purchase. No payment is created here.
CREATE FUNCTION lite_apply_received(oid bigint, rid bigint) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
 o lite_order_summary;
 r lite_receipts;
 payment lite_cash;
 amount_to_add int;
BEGIN
 SELECT * INTO STRICT o FROM lite_order_summary WHERE id=oid;
 SELECT * INTO STRICT r FROM lite_receipts WHERE id=rid AND order_id=oid;
 IF o.product='fee' OR o.cancelled_at IS NOT NULL OR r.payment_state<>'paid'
    OR r.delivered IS NULL OR r.delivered<1 OR r.delivered>coalesce(r.quantity,o.quantity)
    OR r.merchant_order IS DISTINCT FROM o.merchant_order OR r.currency<>o.currency THEN
   RAISE EXCEPTION '请先核对回执的付款状态和实际交付数量';
 END IF;
 IF o.paid_at IS NULL THEN RETURN; END IF;
 SELECT * INTO STRICT payment FROM lite_cash WHERE id=o.payment_id AND order_id=oid AND refund_of IS NULL;
 IF o.net<=0 OR r.transaction_no<>payment.transaction_no OR r.amount<>payment.amount
    OR r.method<>payment.method OR r.payment_fee<>payment.payment_fee OR r.quantity<>o.quantity
    OR r.delivered>o.quantity THEN RAISE EXCEPTION '回执与已核实流水不符，请核对原单'; END IF;
 amount_to_add:=greatest(0,r.delivered-o.delivered);
 IF amount_to_add>0 THEN
   PERFORM lite_buy('deliver',jsonb_build_object('order_id',oid,'quantity',amount_to_add,'at',greatest(now(),o.paid_at)));
 END IF;
 UPDATE lite_delivery_checks SET state='applied',resolved_at=clock_timestamp(),
    added=amount_to_add,revision=revision+1
 WHERE receipt_id=rid AND state='waiting';
END;
$$;

-- The request fingerprint includes the original confirmation and revision.
-- Serialize with refund, cancellation and replacement using the same order lock.
CREATE FUNCTION lite_reconcile_order(op text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 oid bigint:=(p->>'order_id')::bigint;
 rid bigint;
 r lite_receipts;
 previous_check lite_delivery_checks;
 want boolean:=(p->>'confirm_delivery')::boolean;
BEGIN
 PERFORM id FROM lite_orders WHERE id=oid AND cancelled_at IS NULL FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION '订单不存在或已取消'; END IF;
 SELECT id INTO rid FROM lite_receipts WHERE order_id=oid ORDER BY id DESC LIMIT 1;
 IF op='deliver' THEN
   IF (p ? 'expected_delivered' AND (SELECT delivered FROM lite_order_summary WHERE id=oid)
      IS DISTINCT FROM (p->>'expected_delivered')::int) OR
      (p ? 'expected_receipt' AND rid IS DISTINCT FROM (p->>'expected_receipt')::bigint) THEN
     RAISE EXCEPTION '交付记录已更新，请刷新后核对本次新增数量';
   END IF;
   RETURN lite_buy(op,p);
 END IF;
 SELECT * INTO previous_check FROM lite_delivery_checks WHERE receipt_id=rid;
 IF op='receipt' THEN
   PERFORM lite_receipt(p);
 ELSIF op='pay' THEN
   -- The legacy payment routine can also deliver. Only the cumulative
   -- reconciler below may change inventory, even on a combined confirmation.
   PERFORM lite_confirm_payment(p-'confirm_delivery');
 ELSE RAISE EXCEPTION '未知操作';
 END IF;
 SELECT * INTO r FROM lite_receipts WHERE order_id=oid ORDER BY id DESC LIMIT 1;
 IF r.id IS NULL THEN
   IF want THEN RAISE EXCEPTION '请先核对回执的付款状态和实际交付数量'; END IF;
   RETURN oid;
 END IF;

 IF (p ? 'expected_check' AND (p->>'expected_check')::int IS DISTINCT FROM previous_check.revision)
    OR (op='receipt' AND want IS NOT NULL AND (p->>'previous')::bigint IS DISTINCT FROM rid) THEN
   -- Identical receipt and unchanged intent: a replay with a new request id.
   -- A stale form must never change or renew a confirmation.
   IF op='receipt' AND r.id=rid AND ((want AND previous_check.state IN ('waiting','applied'))
      OR (NOT want AND previous_check.state IS DISTINCT FROM 'waiting')) THEN RETURN oid; END IF;
   RAISE EXCEPTION '回执或收货确认已更新，请刷新后核对';
 END IF;
 UPDATE lite_delivery_checks SET state='superseded',resolved_at=clock_timestamp(),revision=revision+1
  WHERE order_id=oid AND state='waiting' AND receipt_id<>r.id;
 IF want IS FALSE THEN
   UPDATE lite_delivery_checks SET state='withdrawn',resolved_at=clock_timestamp(),revision=revision+1
    WHERE receipt_id=r.id AND state='waiting';
 ELSIF want IS TRUE THEN
   IF coalesce(r.delivered,0)<1 OR r.payment_state<>'paid' THEN
     RAISE EXCEPTION '请先核对回执的付款状态和实际交付数量';
   END IF;
   INSERT INTO lite_delivery_checks(receipt_id,order_id,target,state) VALUES(r.id,oid,r.delivered,'waiting')
    ON CONFLICT(receipt_id) DO UPDATE SET state='waiting',confirmed_at=clock_timestamp(),resolved_at=NULL,
      revision=lite_delivery_checks.revision+1 WHERE lite_delivery_checks.state='withdrawn';
 END IF;
 IF EXISTS(SELECT FROM lite_delivery_checks WHERE receipt_id=r.id AND state='waiting') THEN
   PERFORM lite_apply_received(oid,r.id);
 END IF;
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
 IF op IN ('receipt','pay','deliver') THEN
    result_id:=lite_reconcile_order(op,p);
 ELSIF op IN ('order','cancel','replace','refund','allocate') THEN
    IF op='cancel' THEN
       PERFORM 1 FROM lite_orders WHERE id=(p->>'order_id')::bigint FOR UPDATE;
       IF (SELECT payment_state FROM lite_receipts WHERE order_id=(p->>'order_id')::bigint ORDER BY id DESC LIMIT 1)='paid' THEN
          RAISE EXCEPTION '回执显示已付款，请先核对原单'; END IF;
    END IF;
    result_id:=lite_buy(op,p);
 ELSIF op IN ('hold_phone','uncertain_phone','release_phone','spent_phone') THEN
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
  'quotes',coalesce((SELECT jsonb_object_agg(order_id,q) FROM lite_order_quotes q),'{}'),
  'week',coalesce((SELECT jsonb_object_agg(unit_id,verdict) FROM lite_week_snapshots),'{}'),
  'receipts',coalesce((SELECT jsonb_agg(r ORDER BY id DESC) FROM lite_receipts r),'[]'),
  'delivery_checks',coalesce((SELECT jsonb_object_agg(receipt_id,c) FROM lite_delivery_checks c),'{}'),
  'checkout_changes',coalesce((SELECT jsonb_object_agg(order_id,c) FROM lite_checkout_changes c),'{}'),
  'holds',coalesce((SELECT jsonb_agg(e ORDER BY id DESC) FROM lite_entitlements e),'[]')
 )
$$;
