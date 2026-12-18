-- Freeze the seven day observation from the history that was available at
-- the anniversary. Later recovery or removal cannot change that observation.
CREATE TABLE lite_week_snapshots (
 unit_id bigint PRIMARY KEY REFERENCES lite_units,
 as_of timestamptz NOT NULL,
 verdict text NOT NULL CHECK(verdict IN ('healthy','abnormal','unknown')),
 event_id bigint REFERENCES lite_account_events
);
CREATE FUNCTION lite_capture_week() RETURNS integer LANGUAGE plpgsql AS $$
DECLARE n int;
BEGIN
 INSERT INTO lite_week_snapshots(unit_id,as_of,verdict,event_id)
 SELECT u.id,u.used_at+interval '7 days',
   CASE WHEN e.kind='auth' AND e.after_value IN ('401','error') THEN 'abnormal'
    WHEN e.kind='check' AND e.after_value='degraded' THEN 'abnormal'
    WHEN e.kind='check' AND e.after_value='healthy' THEN 'healthy' ELSE 'unknown' END,e.id
 FROM lite_units u JOIN lite_orders o ON o.id=u.order_id
 LEFT JOIN LATERAL (
   SELECT id,kind,after_value FROM lite_account_events
   WHERE account_id=u.account_id AND observed_at BETWEEN u.used_at+interval '6 days' AND u.used_at+interval '7 days'
    AND (kind IN ('check','auth') OR kind='account' AND after_value IN ('removed','upstream_removed'))
   ORDER BY observed_at DESC,id DESC LIMIT 1
 ) e ON true
 WHERE u.used_at<=now()-interval '7 days' AND o.product='account' AND NOT EXISTS(SELECT FROM lite_week_snapshots WHERE unit_id=u.id)
 ON CONFLICT DO NOTHING;
 GET DIAGNOSTICS n=ROW_COUNT;
 RETURN n;
END;
$$;

CREATE FUNCTION lite_sources(aid bigint) RETURNS jsonb LANGUAGE sql STABLE AS $$
 SELECT coalesce(jsonb_agg(jsonb_build_object('id',id,'shop',shop,'product',product,'order_id',order_id,
   'paid_at',paid_at,'delivered_at',delivered_at,'used_at',used_at,'merchant_order',merchant_order,
   'currency',currency,'cost',cost,'replacement_for',replacement_for) ORDER BY used_at DESC),'[]')
 FROM lite_stock WHERE account_id=aid
$$;

CREATE FUNCTION lite_analysis(start_at timestamptz,end_at timestamptz,aid bigint,merchant bigint,batch bigint)
 RETURNS jsonb LANGUAGE sql STABLE AS $$
 WITH filtered AS MATERIALIZED (
    SELECT a.id,a.name,a.created_at,s.merchant_id,s.shop,s.order_id,s.used_at
    FROM lite_account_names a LEFT JOIN LATERAL (
      SELECT u.order_id,u.used_at,o.shop,o.merchant_id FROM lite_units u JOIN lite_orders o ON o.id=u.order_id
      WHERE u.account_id=a.id AND o.product='account' ORDER BY u.used_at DESC LIMIT 1
    ) s ON true
    WHERE (aid=0 OR a.id=aid) AND (merchant=0 OR coalesce(s.merchant_id,-1)=merchant) AND (batch=0 OR batch=s.order_id)
 ), observations AS MATERIALIZED (
    SELECT c.*,a.name,a.shop,a.merchant_id,a.order_id,a.used_at,a.created_at,
      CASE WHEN c.source='manual_check' OR c.prior_source='manual_check' THEN 'manual'
           WHEN c.prior_at IS NULL THEN 'first'
           WHEN c.prior_verdict='degraded' THEN 'ongoing'
           WHEN c.detail->>'version' IS DISTINCT FROM c.prior_detail->>'version'
             OR c.detail->>'interval_minutes' IS DISTINCT FROM c.prior_detail->>'interval_minutes'
             OR c.detail->>'model' IS DISTINCT FROM c.prior_detail->>'model'
             OR coalesce(c.detail->>'interval_minutes','') !~ '^[1-9][0-9]{0,3}$'
             THEN 'different'
           WHEN abs(extract(epoch FROM c.observed_at-c.prior_at)-(c.detail->>'interval_minutes')::integer*60)>45
             OR EXISTS(SELECT FROM lite_account_events x WHERE x.account_id=c.account_id AND x.kind='check'
               AND x.observed_at>c.prior_at AND x.observed_at<c.observed_at AND x.after_value='inconclusive')
             THEN 'gap'
           ELSE 'paired' END AS coverage
    FROM lite_check_pairs c JOIN filtered a ON a.id=c.account_id
    WHERE c.observed_at>=start_at AND c.observed_at<end_at
    ORDER BY c.observed_at DESC,c.id DESC LIMIT 5001
 ), details AS (
    SELECT o.id,o.account_id,o.name,o.shop,o.merchant_id,o.order_id,o.prior_at,o.observed_at,o.verdict,o.coverage,
      o.prior_verdict,o.source,o.detail->>'model' model,(o.detail->>'interval_minutes') interval_minutes,
      floor(extract(epoch FROM o.observed_at-coalesce(o.used_at,o.created_at))/3600) age_hours,m.*
    FROM (SELECT * FROM observations LIMIT 5000) o LEFT JOIN LATERAL lite_window_metrics(o.account_id,o.prior_at) m ON o.prior_verdict='healthy'
 )
 SELECT jsonb_build_object('rows',coalesce((SELECT jsonb_agg(d ORDER BY observed_at DESC,id DESC) FROM details d),'[]'),
  'truncated',(SELECT count(*)>5000 FROM observations),
  'uncertain',(SELECT count(*) FROM lite_account_events e JOIN filtered a ON a.id=e.account_id
     WHERE kind='check' AND after_value='inconclusive' AND observed_at>=start_at AND observed_at<end_at))
$$;
