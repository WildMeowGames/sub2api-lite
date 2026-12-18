-- Billing and delivery are independent observations. A service reference
-- alone is never accepted as evidence of a charge.
CREATE TABLE lite_phone_reviews (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 hold_id bigint NOT NULL REFERENCES lite_entitlements,
 merchant_id bigint NOT NULL REFERENCES lite_merchants,
 source text NOT NULL DEFAULT 'owner' CHECK(source='owner'),
 billing text NOT NULL CHECK(billing IN ('uncertain','used','released')),
 delivery text NOT NULL CHECK(delivery IN ('unknown','received','missing','expired')),
 reason text NOT NULL CHECK(reason IN ('manual_review','no_delivery','timeout','network','rejected','expired','unexpected')),
 service_ref text CHECK (service_ref ~ '^[a-zA-Z0-9_.:/-]{1,128}$'),
 occurred_at timestamptz NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX lite_phone_review_hold ON lite_phone_reviews(hold_id,id DESC);
CREATE UNIQUE INDEX lite_phone_charge_reference ON lite_phone_reviews(merchant_id,service_ref)
 WHERE billing='used' AND service_ref IS NOT NULL;

ALTER FUNCTION lite_entitlement(text,jsonb) RENAME TO lite_transition_entitlement;
CREATE FUNCTION lite_entitlement(op text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 h lite_entitlements;
 u lite_units;
 details lite_phone_reviews;
 ref text:=nullif(btrim(p->>'service_ref'),'');
 ref_time timestamptz:=coalesce((p->>'observed_at')::timestamptz,clock_timestamp());
 previous lite_phone_reviews;
BEGIN
 IF op='hold_phone' THEN RETURN lite_transition_entitlement(op,p); END IF;
 PERFORM id FROM lite_authorizations WHERE id=(p->>'job_id')::bigint FOR UPDATE;
 SELECT * INTO h FROM lite_entitlements WHERE id=(p->>'hold_id')::bigint AND job_id=(p->>'job_id')::bigint
    AND state IN ('reserved','uncertain') FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION '这份权益已经处理，请刷新记录'; END IF;
 SELECT * INTO previous FROM lite_phone_reviews WHERE hold_id=h.id ORDER BY id DESC LIMIT 1;
 IF p ? 'previous_review' AND previous.id IS DISTINCT FROM (p->>'previous_review')::bigint THEN
    RAISE EXCEPTION '扣费核对记录已变化，请先刷新任务';
 END IF;
 IF ref_time>clock_timestamp()+interval '1 minute' OR ref_time < h.reserved_at-interval '1 minute'
    OR ref_time<previous.occurred_at THEN RAISE EXCEPTION '请核对结果发生时间和上次记录'; END IF;
 IF ref IS NOT NULL AND ref !~ '^[a-zA-Z0-9_.:/-]{1,128}$' THEN RAISE EXCEPTION '请填写单次服务的流水号'; END IF;
 IF op<>'uncertain_phone' OR h.state<>'uncertain' THEN
   PERFORM lite_transition_entitlement(op,p);
 END IF;
 SELECT * INTO STRICT u FROM lite_units WHERE id=h.unit_id;
 SELECT * INTO STRICT h FROM lite_entitlements WHERE id=h.id;
 BEGIN
   INSERT INTO lite_phone_reviews(hold_id,merchant_id,billing,delivery,reason,service_ref,occurred_at)
    VALUES(h.id,(SELECT merchant_id FROM lite_orders WHERE id=u.order_id),h.state,
        coalesce(p->>'delivery_result','unknown'),coalesce(p->>'review_reason','manual_review'),
        coalesce(ref,previous.service_ref),ref_time) RETURNING * INTO details;
 EXCEPTION WHEN unique_violation THEN
    RAISE EXCEPTION '此商家的服务流水号已登记扣费，未重复消耗';
 END;
 INSERT INTO lite_activity(scope,step,outcome,reason,account_id,order_id,job_id,info)
 VALUES('inventory','phone_review',
   CASE WHEN h.state='uncertain' OR h.state='used' AND details.delivery IN ('missing','expired')
    OR h.state='released' AND details.delivery='received' THEN 'attention' ELSE 'ok' END,
   details.reason,u.account_id,u.order_id,h.job_id,
   jsonb_strip_nulls(jsonb_build_object('hold_id',h.id,'unit_id',h.unit_id,'review_id',details.id,
     'source',details.source,'billing',details.billing,'delivery_result',details.delivery,
     'observed_at',details.occurred_at,'elapsed_ms',greatest(0,round(extract(epoch FROM details.occurred_at-h.reserved_at)*1000)))));
 RETURN h.id;
END;
$$;

CREATE OR REPLACE FUNCTION lite_book_details() RETURNS jsonb LANGUAGE sql STABLE AS $$
 SELECT lite_books()||jsonb_build_object(
  'quotes',coalesce((SELECT jsonb_object_agg(order_id,q) FROM lite_order_quotes q),'{}'),
  'week',coalesce((SELECT jsonb_object_agg(unit_id,verdict) FROM lite_week_snapshots),'{}'),
  'receipts',coalesce((SELECT jsonb_agg(r ORDER BY id DESC) FROM lite_receipts r),'[]'),
  'delivery_checks',coalesce((SELECT jsonb_object_agg(receipt_id,c) FROM lite_delivery_checks c),'{}'),
  'checkout_changes',coalesce((SELECT jsonb_object_agg(order_id,c) FROM lite_checkout_changes c),'{}'),
  'phone_reviews',coalesce((SELECT jsonb_agg(pr ORDER BY id DESC) FROM lite_phone_reviews pr),'[]'),
  'holds',coalesce((SELECT jsonb_agg(e ORDER BY id DESC) FROM lite_entitlements e),'[]')
 )
$$;
