-- Reconcile a charge against its own job, even after the account stock
-- has been reused, the entitlement expired, or the order was refunded.
CREATE OR REPLACE FUNCTION lite_entitlement(op text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 j lite_authorizations;
 h lite_entitlements;
 u lite_units;
 details lite_phone_reviews;
 ref text:=nullif(btrim(p->>'service_ref'),'');
 ref_time timestamptz:=coalesce((p->>'observed_at')::timestamptz,clock_timestamp());
 previous lite_phone_reviews;
 followup boolean:=op='review_phone';
 merchant bigint;
 delivery_new text:=coalesce(p->>'delivery_result','unknown');
 reason_new text:=coalesce(p->>'review_reason','manual_review');
BEGIN
 SELECT * INTO j FROM lite_authorizations WHERE id=(p->>'job_id')::bigint FOR UPDATE;
 IF NOT FOUND OR j.unit_id IS NULL THEN RAISE EXCEPTION '请选择库存授权任务'; END IF;
 IF op='hold_phone' THEN
   IF j.status<>'waiting' OR NOT EXISTS(SELECT FROM lite_stock WHERE id=j.unit_id AND state='reserved') THEN
     RAISE EXCEPTION '任务未等待授权或原库存不可用'; END IF;
   IF EXISTS(SELECT FROM lite_entitlements WHERE job_id=j.id AND state IN ('reserved','uncertain')) THEN
     RAISE EXCEPTION '此任务已有预留或待核对的权益'; END IF;
   SELECT t.* INTO u FROM lite_units t JOIN lite_orders o ON t.order_id=o.id
    WHERE o.product='phone' AND t.delivered_at IS NOT NULL AND t.reserved_at IS NULL
      AND t.void_at IS NULL AND t.used_at IS NULL AND (t.expires_at IS NULL OR t.expires_at>now())
      AND (p->>'unit_id' IS NULL OR t.id=(p->>'unit_id')::bigint)
    ORDER BY t.expires_at NULLS LAST,t.delivered_at,t.id LIMIT 1 FOR UPDATE OF t SKIP LOCKED;
   IF NOT FOUND THEN RAISE EXCEPTION '没有可用的接码权益，未追加采购'; END IF;
   UPDATE lite_units SET reserved_at=now() WHERE id=u.id;
   INSERT INTO lite_entitlements(job_id,unit_id,state) VALUES(j.id,u.id,'reserved') RETURNING id INTO h.id;
   RETURN h.id;
 END IF;

 -- Lock the stock row before the hold, in the same order as expiration and a full refund.
 SELECT t.* INTO u FROM lite_units t JOIN lite_entitlements e ON e.unit_id=t.id
   WHERE e.id=(p->>'hold_id')::bigint AND e.job_id=j.id FOR UPDATE OF t;
 SELECT * INTO h FROM lite_entitlements WHERE id=(p->>'hold_id')::bigint AND job_id=(p->>'job_id')::bigint
    AND (followup AND state='used' OR NOT followup AND state IN ('reserved','uncertain')) FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION '这份权益已经处理，请刷新记录'; END IF;
 SELECT * INTO previous FROM lite_phone_reviews WHERE hold_id=h.id ORDER BY id DESC LIMIT 1;
 IF (followup OR p ? 'previous_review') AND previous.id IS DISTINCT FROM (p->>'previous_review')::bigint THEN
    RAISE EXCEPTION '扣费核对记录已变化，请先刷新任务';
 END IF;
 IF ref_time>clock_timestamp()+interval '1 minute' OR ref_time < h.reserved_at-interval '1 minute'
    OR (ref_time<previous.occurred_at AND NOT (op='spent_phone' AND previous.billing='uncertain')) THEN RAISE EXCEPTION '请核对结果发生时间和上次记录'; END IF;
 IF ref IS NOT NULL AND ref !~ '^[a-zA-Z0-9_.:/-]{1,128}$' THEN RAISE EXCEPTION '请填写单次服务的流水号'; END IF;
 ref:=coalesce(ref,previous.service_ref);
 -- A bill may predate the network incident which led to the first review.
 -- It confirms the charge, without erasing an already observed delivery.
 IF delivery_new='unknown' AND previous.delivery IS NOT NULL AND NOT followup THEN
   delivery_new:=previous.delivery;
 END IF;
 IF previous.delivery='received' AND delivery_new<>'received' THEN
   RAISE EXCEPTION '已核实的交付不能退回待确认或未收到';
 END IF;
 IF followup THEN
   IF previous.service_ref IS NOT NULL AND previous.service_ref<>ref THEN
     RAISE EXCEPTION '已扣费的服务流水号不能替换，请核对原记录';
   END IF;
   IF previous.delivery IN ('expired','missing') AND delivery_new='unknown' THEN
     RAISE EXCEPTION '已核实的交付不能退回待确认或未收到';
   END IF;
   IF (previous.delivery,previous.reason,previous.service_ref) IS NOT DISTINCT FROM (delivery_new,reason_new,ref) THEN
     RETURN h.id;
   END IF;
 ELSIF op='uncertain_phone' THEN
   IF h.state='reserved' THEN
     UPDATE lite_entitlements SET state='uncertain',uncertain_at=clock_timestamp() WHERE id=h.id RETURNING * INTO h;
   END IF;
 ELSIF op='release_phone' THEN
   UPDATE lite_entitlements SET state='released',resolved_at=clock_timestamp() WHERE id=h.id RETURNING * INTO h;
   UPDATE lite_units SET reserved_at=NULL WHERE id=u.id AND used_at IS NULL;
 ELSIF op='spent_phone' THEN
   IF u.used_at IS NOT NULL OR (h.state='reserved' AND (u.void_at IS NOT NULL OR u.expires_at<=now())) THEN
     RAISE EXCEPTION '权益已失效或已使用，请核对原记录';
   END IF;
   -- A skipped task can have its account stock reserved again by someone else.
   -- Only completion of this specific task establishes an automatic owner.
   UPDATE lite_units SET used_at=ref_time,reserved_at=NULL,
     account_id=CASE WHEN j.status='done' THEN j.account_id END,
     expires_at=least(expires_at,ref_time+make_interval(hours=>validity_hours))
     WHERE id=u.id RETURNING * INTO u;
   UPDATE lite_entitlements SET state='used',resolved_at=clock_timestamp() WHERE id=h.id RETURNING * INTO h;
   IF u.account_id IS NOT NULL THEN
     INSERT INTO lite_account_events(account_id,kind,source,after_value,detail)
       VALUES(u.account_id,'purchase','local','consume',jsonb_build_object('order_id',u.order_id,'unit_id',u.id,'job_id',j.id));
   END IF;
 ELSE RAISE EXCEPTION '请核对权益处理状态';
 END IF;
 SELECT merchant_id INTO STRICT merchant FROM lite_orders WHERE id=u.order_id;
 IF h.state='used' AND ref IS NOT NULL THEN
   INSERT INTO lite_phone_charge_refs(merchant_id,service_ref,hold_id) VALUES(merchant,ref,h.id)
     ON CONFLICT DO NOTHING;
   IF NOT FOUND AND NOT EXISTS(SELECT FROM lite_phone_charge_refs WHERE merchant_id=merchant AND service_ref=ref AND hold_id=h.id) THEN
     RAISE EXCEPTION '此商家的服务流水号已登记扣费，未重复消耗';
   END IF;
 END IF;
 INSERT INTO lite_phone_reviews(hold_id,merchant_id,billing,delivery,reason,service_ref,occurred_at)
    VALUES(h.id,merchant,h.state,delivery_new,reason_new,ref,ref_time) RETURNING * INTO details;
 INSERT INTO lite_activity(scope,step,outcome,reason,account_id,order_id,job_id,info)
 VALUES('inventory','phone_review',
   CASE WHEN h.state='uncertain' OR h.state='used' AND details.delivery<>'received'
    OR h.state='released' AND details.delivery='received' THEN 'attention' ELSE 'ok' END,
   details.reason,u.account_id,u.order_id,h.job_id,
   jsonb_strip_nulls(jsonb_build_object('hold_id',h.id,'unit_id',h.unit_id,'review_id',details.id,
     'previous_review',previous.id,'previous_delivery',previous.delivery,'job_status',j.status,
     'void_at',u.void_at,'expires_at',u.expires_at,
     'source',details.source,'billing',details.billing,'delivery_result',details.delivery,
     'observed_at',details.occurred_at,'elapsed_ms',greatest(0,round(extract(epoch FROM details.occurred_at-h.reserved_at)*1000)))));
 RETURN h.id;
END;
$$;

DROP FUNCTION lite_transition_entitlement(text,jsonb);

-- Reporting a historical charge after full credit gives the same result as
-- reporting it before the credit. The original void time remains available.
CREATE OR REPLACE VIEW lite_stock AS
 SELECT u.*,o.product,o.shop,o.merchant_id,o.currency,o.paid_at,o.merchant_order,
  CASE WHEN o.product='phone' AND u.used_at IS NOT NULL THEN 'used'
       WHEN u.void_at IS NOT NULL THEN 'void' WHEN u.used_at IS NOT NULL THEN 'used'
       WHEN u.delivered_at IS NULL THEN 'pending' WHEN u.expires_at<=now() THEN 'expired'
       WHEN u.reserved_at IS NOT NULL THEN 'reserved' ELSE 'ready' END AS state,
  coalesce(b.remaining,CASE WHEN replacement_for IS NOT NULL THEN 0 ELSE trunc(o.net/o.quantity)+
    CASE WHEN u.ordinal<=mod(o.net,o.quantity) THEN 1 ELSE 0 END END) AS cost
 FROM lite_units u JOIN lite_order_summary o ON o.id=u.order_id
 LEFT JOIN lite_phone_balances b ON b.unit_id=u.id;

-- A manually assigned charge from a skipped task may use only a source
-- already active at charge time, never a later reuse of the same stock.
CREATE OR REPLACE VIEW lite_phone_attribution AS
 SELECT p.id AS unit_id,coalesce(r.occurred_at,p.used_at) AS charged_at,
   CASE WHEN s.currency=o.currency THEN s.id END AS target_unit,
   CASE WHEN p.account_id IS NULL THEN 'no_owner'
        WHEN s.id IS NULL THEN 'no_source'
        WHEN s.currency<>o.currency THEN 'currency'
        WHEN s.id=j.unit_id THEN 'task' ELSE 'time' END AS reason
 FROM lite_units p JOIN lite_orders o ON p.order_id=o.id AND o.product='phone'
 LEFT JOIN lite_entitlements h ON h.unit_id=p.id AND h.state='used'
 LEFT JOIN lite_authorizations j ON j.id=h.job_id AND j.status='done' AND j.account_id=p.account_id
 LEFT JOIN LATERAL (
   SELECT occurred_at FROM lite_phone_reviews WHERE hold_id=h.id AND billing='used' ORDER BY id LIMIT 1
 ) r ON true
 LEFT JOIN LATERAL (
   SELECT u.id,a.currency FROM lite_units u JOIN lite_orders a ON a.id=u.order_id AND a.product='account'
   WHERE u.account_id=p.account_id AND u.used_at IS NOT NULL
     AND (u.id=j.unit_id OR u.used_at<=coalesce(r.occurred_at,p.used_at)
       AND (u.void_at IS NULL OR u.void_at>coalesce(r.occurred_at,p.used_at)))
   ORDER BY (u.id=j.unit_id) DESC NULLS LAST,u.used_at DESC,u.id DESC LIMIT 1
 ) s ON true
 WHERE p.used_at IS NOT NULL;

-- An unassigned charge is visible in the reconciliation list. Only an
-- explicit owner selection can attach it after the original job has ended.
ALTER FUNCTION lite_correct(text,jsonb) RENAME TO lite_correct_assigned;
CREATE FUNCTION lite_correct(op text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 u lite_units;
 aid bigint:=(p->>'account_id')::bigint;
 jid bigint;
BEGIN
 IF op<>'rebind' OR p->'previous' IS DISTINCT FROM 'null'::jsonb THEN
   RETURN lite_correct_assigned(op,p);
 END IF;
 PERFORM id FROM accounts WHERE id=aid AND deleted_at IS NULL AND parent_account_id IS NULL AND platform='openai' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION '请选择有效账号'; END IF;
 SELECT j.id INTO jid FROM lite_entitlements e JOIN lite_authorizations j ON j.id=e.job_id
   WHERE e.unit_id=(p->>'unit_id')::bigint AND e.state='used' AND j.status='skipped' FOR UPDATE OF j;
 IF NOT FOUND THEN RAISE EXCEPTION '请先核对原授权任务和扣费记录'; END IF;
 UPDATE lite_units SET account_id=aid WHERE id=(p->>'unit_id')::bigint AND account_id IS NULL AND used_at IS NOT NULL
   AND void_at IS NULL AND order_id IN (SELECT id FROM lite_orders WHERE product='phone') RETURNING * INTO u;
 IF NOT FOUND THEN RAISE EXCEPTION '原归属已发生变化或目标账号相同'; END IF;
 INSERT INTO lite_account_events(account_id,kind,source,after_value,detail) VALUES(aid,'purchase','local','rebind',
   jsonb_build_object('order_id',u.order_id,'unit_id',u.id,'job_id',jid,'new_account',aid));
 RETURN u.id;
END;
$$;
