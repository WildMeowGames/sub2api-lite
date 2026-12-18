-- Authentication and audio observations are independent. A token rotation
-- cannot erase a useful audio observation or establish recovery from a 401.
CREATE OR REPLACE FUNCTION lite_capture_week() RETURNS integer LANGUAGE plpgsql AS $$
DECLARE n int;
BEGIN
 WITH due AS MATERIALIZED (
   SELECT u.id,u.account_id,u.used_at+interval '168 hours' AS cutoff
   FROM lite_units u JOIN lite_orders o ON o.id=u.order_id
   WHERE u.used_at<=now()-interval '168 hours' AND o.product='account' AND u.account_id IS NOT NULL
     AND NOT EXISTS(SELECT FROM lite_week_snapshots WHERE unit_id=u.id)
   FOR UPDATE OF u SKIP LOCKED
 )
 INSERT INTO lite_week_snapshots(unit_id,as_of,verdict,event_id)
 SELECT u.id,u.cutoff,
   CASE WHEN removal.after_value='upstream_removed' THEN 'abnormal'
        WHEN removal.id IS NOT NULL THEN 'unknown'
        WHEN auth.after_value IN ('401','error') THEN 'abnormal'
        WHEN audio.after_value='degraded' THEN 'abnormal'
        WHEN audio.after_value='healthy' THEN 'healthy'
        ELSE 'unknown' END,
   coalesce(removal.id,CASE WHEN auth.after_value IN ('401','error') THEN auth.id END,audio.id,unclear.id)
 FROM due u
 LEFT JOIN LATERAL (
   SELECT id,after_value FROM lite_account_events WHERE account_id=u.account_id AND kind='account'
     AND after_value IN ('removed','upstream_removed') AND observed_at<=u.cutoff
   ORDER BY observed_at DESC,id DESC LIMIT 1
 ) removal ON true
 LEFT JOIN LATERAL (
   SELECT id,after_value FROM lite_account_events WHERE account_id=u.account_id AND kind='auth'
     AND after_value IN ('401','error','active') AND observed_at BETWEEN u.cutoff-interval '24 hours' AND u.cutoff
   ORDER BY observed_at DESC,id DESC LIMIT 1
 ) auth ON true
 LEFT JOIN LATERAL (
   SELECT id,after_value FROM lite_account_events WHERE account_id=u.account_id AND kind='check'
     AND after_value IN ('healthy','degraded') AND observed_at BETWEEN u.cutoff-interval '24 hours' AND u.cutoff
   ORDER BY observed_at DESC,id DESC LIMIT 1
 ) audio ON true
 LEFT JOIN LATERAL (
   SELECT id FROM lite_account_events WHERE account_id=u.account_id AND kind='check'
     AND after_value='inconclusive' AND observed_at BETWEEN u.cutoff-interval '24 hours' AND u.cutoff
   ORDER BY observed_at DESC,id DESC LIMIT 1
 ) unclear ON audio.id IS NULL
 ON CONFLICT DO NOTHING;
 GET DIAGNOSTICS n=ROW_COUNT;
 RETURN n;
END;
$$;

CREATE OR REPLACE FUNCTION lite_book_details() RETURNS jsonb LANGUAGE sql STABLE AS $$
 SELECT lite_books()||jsonb_build_object(
  'checkouts',coalesce((SELECT jsonb_object_agg(c.order_id,c) FROM (
     SELECT DISTINCT ON (order_id) order_id,id,state,started_at,resolved_at
     FROM lite_checkout_attempts ORDER BY order_id,id DESC) c),'{}'),
  'quotes',coalesce((SELECT jsonb_object_agg(order_id,q) FROM lite_order_quotes q),'{}'),
  'week_details',coalesce((SELECT jsonb_object_agg(w.unit_id,jsonb_strip_nulls(jsonb_build_object(
     'as_of',w.as_of,'event_id',w.event_id,'observed_at',e.observed_at,'kind',e.kind,'result',e.after_value)))
     FROM lite_week_snapshots w LEFT JOIN lite_account_events e ON e.id=w.event_id),'{}'),
  'week',coalesce((SELECT jsonb_object_agg(unit_id,verdict) FROM lite_week_snapshots),'{}'),
  'receipts',coalesce((SELECT jsonb_agg(r ORDER BY id DESC) FROM lite_receipts r),'[]'),
  'delivery_checks',coalesce((SELECT jsonb_object_agg(receipt_id,c) FROM lite_delivery_checks c),'{}'),
  'checkout_changes',coalesce((SELECT jsonb_object_agg(order_id,c) FROM lite_checkout_changes c),'{}'),
  'phone_reviews',coalesce((SELECT jsonb_agg(pr ORDER BY id DESC) FROM lite_phone_reviews pr),'[]'),
  'holds',coalesce((SELECT jsonb_agg(e ORDER BY id DESC) FROM lite_entitlements e),'[]')
 )
$$;
