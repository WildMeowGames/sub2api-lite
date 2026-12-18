-- A charge belongs to exactly one reservation. Delivery may be recorded
-- several times after the charge, including when the job has already closed.
CREATE TABLE lite_phone_charge_refs (
 merchant_id bigint NOT NULL REFERENCES lite_merchants,
 service_ref text NOT NULL,
 hold_id bigint NOT NULL UNIQUE REFERENCES lite_entitlements,
 PRIMARY KEY(merchant_id,service_ref)
);
INSERT INTO lite_phone_charge_refs(merchant_id,service_ref,hold_id)
 SELECT merchant_id,service_ref,hold_id FROM lite_phone_reviews WHERE billing='used' AND service_ref IS NOT NULL;
DROP INDEX lite_phone_charge_reference;

CREATE OR REPLACE FUNCTION lite_entitlement(op text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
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
 IF op='hold_phone' THEN RETURN lite_transition_entitlement(op,p); END IF;
 PERFORM id FROM lite_authorizations WHERE id=(p->>'job_id')::bigint FOR UPDATE;
 SELECT * INTO h FROM lite_entitlements WHERE id=(p->>'hold_id')::bigint AND job_id=(p->>'job_id')::bigint
    AND (followup AND state='used' OR NOT followup AND state IN ('reserved','uncertain')) FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION '这份权益已经处理，请刷新记录'; END IF;
 SELECT * INTO previous FROM lite_phone_reviews WHERE hold_id=h.id ORDER BY id DESC LIMIT 1;
 IF (followup OR p ? 'previous_review') AND previous.id IS DISTINCT FROM (p->>'previous_review')::bigint THEN
    RAISE EXCEPTION '扣费核对记录已变化，请先刷新任务';
 END IF;
 IF ref_time>clock_timestamp()+interval '1 minute' OR ref_time < h.reserved_at-interval '1 minute'
    OR ref_time<previous.occurred_at THEN RAISE EXCEPTION '请核对结果发生时间和上次记录'; END IF;
 IF ref IS NOT NULL AND ref !~ '^[a-zA-Z0-9_.:/-]{1,128}$' THEN RAISE EXCEPTION '请填写单次服务的流水号'; END IF;
 ref:=coalesce(ref,previous.service_ref);
 IF followup THEN
   IF previous.service_ref IS NOT NULL AND previous.service_ref<>ref THEN
     RAISE EXCEPTION '已扣费的服务流水号不能替换，请核对原记录';
   END IF;
   IF previous.delivery='received' AND delivery_new<>'received' OR
      previous.delivery IN ('expired','missing') AND delivery_new='unknown' THEN
     RAISE EXCEPTION '已核实的交付不能退回待确认或未收到';
   END IF;
   IF (previous.delivery,previous.reason,previous.service_ref) IS NOT DISTINCT FROM (delivery_new,reason_new,ref) THEN
     RETURN h.id;
   END IF;
 ELSIF op<>'uncertain_phone' OR h.state<>'uncertain' THEN
   PERFORM lite_transition_entitlement(op,p);
 END IF;
 SELECT * INTO STRICT u FROM lite_units WHERE id=h.unit_id;
 SELECT * INTO STRICT h FROM lite_entitlements WHERE id=h.id;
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
     'previous_review',previous.id,'previous_delivery',previous.delivery,
     'source',details.source,'billing',details.billing,'delivery_result',details.delivery,
     'observed_at',details.occurred_at,'elapsed_ms',greatest(0,round(extract(epoch FROM details.occurred_at-h.reserved_at)*1000)))));
 RETURN h.id;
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
