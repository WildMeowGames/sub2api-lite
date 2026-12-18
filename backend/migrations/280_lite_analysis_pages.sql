-- Select the source that applied at observation time. Both sides of a pair
-- must belong to the same source and detection configuration to be comparable.
CREATE INDEX lite_check_range ON lite_account_events(observed_at DESC,id DESC)
 WHERE kind='check' AND after_value IN ('healthy','degraded');
CREATE INDEX lite_uncertain_range ON lite_account_events(observed_at,account_id)
 WHERE kind='check' AND after_value='inconclusive';

CREATE FUNCTION lite_analysis_page(start_at timestamptz,end_at timestamptz,aid bigint,merchant bigint,batch bigint,
 before_id bigint) RETURNS jsonb LANGUAGE sql STABLE AS $$
 WITH owners AS MATERIALIZED (
    SELECT id,name,created_at FROM lite_account_names WHERE aid=0 OR id=aid
 ), sources AS MATERIALIZED (
    SELECT u.account_id,u.order_id,u.used_at,u.void_at,o.shop,o.merchant_id FROM lite_units u
    JOIN lite_orders o ON o.id=u.order_id WHERE o.product='account' AND u.account_id IS NOT NULL
       AND u.used_at<end_at AND (u.void_at IS NULL OR u.void_at>=start_at)
 ), page AS MATERIALIZED (
    SELECT c.id,c.account_id,c.observed_at,c.source,c.detail,c.after_value verdict,
       a.name,a.created_at,s.shop,s.order_id,s.merchant_id,s.used_at
    FROM lite_account_events c JOIN owners a ON a.id=c.account_id
    LEFT JOIN sources s ON s.account_id=c.account_id AND c.observed_at>=s.used_at
       AND (s.void_at IS NULL OR c.observed_at<s.void_at)
    WHERE c.kind='check' AND c.after_value IN ('healthy','degraded')
       AND c.observed_at>=start_at AND c.observed_at<end_at
       AND (before_id=0 OR (c.observed_at,c.id)<(SELECT observed_at,id FROM lite_account_events WHERE id=before_id))
       AND (merchant=0 OR coalesce(s.merchant_id,-1)=merchant) AND (batch=0 OR s.order_id=batch)
    ORDER BY c.observed_at DESC,c.id DESC LIMIT 5001
 ), pairs AS (
    SELECT e.*,p.id prior_id,p.observed_at prior_at,p.source prior_source,p.detail prior_detail,p.after_value prior_verdict
    FROM (SELECT * FROM page ORDER BY observed_at DESC,id DESC LIMIT 5000) e
    LEFT JOIN LATERAL (
      SELECT id,observed_at,source,detail,after_value FROM lite_account_events
      WHERE account_id=e.account_id AND kind='check' AND after_value IN ('healthy','degraded')
        AND (observed_at,id)<(e.observed_at,e.id)
      ORDER BY observed_at DESC,id DESC LIMIT 1
    ) p ON true
 ), observations AS (
    SELECT c.*,
      CASE WHEN c.source='manual_check' OR c.prior_source='manual_check' THEN 'manual'
           WHEN c.prior_at IS NULL THEN 'first'
           WHEN c.prior_verdict='degraded' THEN 'ongoing'
           WHEN c.source<>'automatic_check' OR c.prior_source<>'automatic_check'
             OR c.used_at>c.prior_at
             OR EXISTS(SELECT FROM lite_units u JOIN lite_orders o ON o.id=u.order_id
               WHERE u.account_id=c.account_id AND o.product='account' AND u.void_at>c.prior_at AND u.void_at<=c.observed_at)
             OR coalesce(c.detail->>'version','')='' OR coalesce(c.detail->>'model','')=''
             OR c.detail->>'version' IS DISTINCT FROM c.prior_detail->>'version'
             OR c.detail->>'interval_minutes' IS DISTINCT FROM c.prior_detail->>'interval_minutes'
             OR c.detail->>'model' IS DISTINCT FROM c.prior_detail->>'model'
             OR coalesce(c.detail->>'interval_minutes','') !~ '^[1-9][0-9]{0,3}$' THEN 'different'
           WHEN abs(extract(epoch FROM c.observed_at-c.prior_at)-(c.detail->>'interval_minutes')::integer*60)>45
             OR EXISTS(SELECT FROM lite_account_events x WHERE x.account_id=c.account_id AND x.kind='check'
               AND (x.observed_at,x.id)>(c.prior_at,c.prior_id) AND (x.observed_at,x.id)<(c.observed_at,c.id)
               AND x.after_value='inconclusive') THEN 'gap'
           ELSE 'paired' END AS coverage
    FROM pairs c
 ), details AS (
    SELECT o.id,o.account_id,o.name,o.shop,o.merchant_id,o.order_id,o.prior_at,o.observed_at,o.verdict,o.coverage,
      o.prior_verdict,o.source,o.detail->>'model' model,o.detail->>'interval_minutes' interval_minutes,
      floor(extract(epoch FROM o.observed_at-coalesce(o.used_at,o.created_at))/3600) age_hours,m.*
    FROM observations o LEFT JOIN LATERAL lite_window_metrics(o.account_id,o.prior_at) m ON o.prior_verdict='healthy'
 )
 SELECT jsonb_build_object('rows',coalesce((SELECT jsonb_agg(d ORDER BY observed_at DESC,id DESC) FROM details d),'[]'),
   'truncated',(SELECT count(*)>5000 FROM page),
   'uncertain',CASE WHEN before_id=0 THEN (
      SELECT count(*) FROM lite_account_events e JOIN owners a ON a.id=e.account_id
      LEFT JOIN sources s ON s.account_id=e.account_id AND e.observed_at>=s.used_at AND (s.void_at IS NULL OR e.observed_at<s.void_at)
      WHERE e.kind='check' AND e.after_value='inconclusive' AND e.observed_at>=start_at AND e.observed_at<end_at
        AND (merchant=0 OR coalesce(s.merchant_id,-1)=merchant) AND (batch=0 OR s.order_id=batch)) END)
$$;

CREATE OR REPLACE FUNCTION lite_analysis(start_at timestamptz,end_at timestamptz,aid bigint,merchant bigint,batch bigint)
 RETURNS jsonb LANGUAGE sql STABLE AS $$
 SELECT lite_analysis_page(start_at,end_at,aid,merchant,batch,0)
$$;

-- A selected normal check is a control, so show its own time window too.
CREATE OR REPLACE FUNCTION lite_account_review(aid bigint, selected bigint) RETURNS jsonb LANGUAGE sql STABLE AS $$
 WITH incidents AS MATERIALIZED (
    SELECT id,observed_at,prior_at FROM lite_check_pairs WHERE account_id=aid AND verdict='degraded'
     AND prior_verdict IS DISTINCT FROM 'degraded' ORDER BY observed_at DESC,id DESC
 ), target AS (
    SELECT id,observed_at,prior_at,prior_verdict,verdict FROM lite_check_pairs
    WHERE account_id=aid AND (selected>0 AND id=selected OR selected=0 AND verdict='degraded'
      AND prior_verdict IS DISTINCT FROM 'degraded') ORDER BY observed_at DESC,id DESC LIMIT 1
 ), bounds AS (
    SELECT coalesce(CASE WHEN t.prior_verdict='healthy' THEN t.prior_at END,t.observed_at,now()) AS pivot,
      coalesce(t.observed_at,now()) AS detected,t.prior_at,t.prior_verdict,t.verdict,t.id
    FROM (VALUES(1)) x(n) LEFT JOIN target t ON true
 ), span AS (
    SELECT *,pivot-interval '30 minutes' AS from_at,least(now(),detected+interval '10 minutes') AS to_at FROM bounds
 ), loads AS MATERIALIZED (
    SELECT minute,peak,starts,busy_ms,levels_ms FROM lite_account_load,span
    WHERE account_id=aid AND minute>=date_trunc('minute',from_at) AND minute<=to_at
      AND (minute<=pivot+interval '30 minutes' OR minute>=detected-interval '30 minutes')
 ), levels AS (
    SELECT minute,jsonb_object_agg(k,v) levels_ms FROM (
     SELECT minute,key k,sum(value::bigint) v FROM loads,jsonb_each_text(levels_ms) GROUP BY minute,key
    ) t GROUP BY minute
 ), requests AS (
    SELECT date_trunc('minute',created_at) AS minute,model,input_tokens,output_tokens,
      cache_read_tokens,cache_creation_tokens,duration_ms,false AS failed
    FROM usage_logs,span WHERE account_id=aid AND api_key_id>0 AND created_at>=from_at AND created_at<=to_at
      AND (created_at<=pivot+interval '30 minutes' OR created_at>=detected-interval '30 minutes')
    UNION ALL
    SELECT date_trunc('minute',created_at),model,0,0,0,0,duration_ms,true
    FROM ops_error_logs,span WHERE account_id=aid AND api_key_id>0 AND created_at>=from_at AND created_at<=to_at
      AND (created_at<=pivot+interval '30 minutes' OR created_at>=detected-interval '30 minutes')
 ), minutes AS (
    SELECT * FROM (SELECT minute,max(peak) peak,sum(starts) starts,round(sum(busy_ms)/60000,3) AS mean
      FROM loads GROUP BY minute) l FULL JOIN (
      SELECT minute,count(*) FILTER(WHERE NOT failed) completed,count(*) FILTER(WHERE failed) errors,
       string_agg(DISTINCT model,', ') models,sum(input_tokens) input,sum(output_tokens) output,
       sum(cache_read_tokens) cached,sum(cache_creation_tokens) written,round(avg(duration_ms)) latency
      FROM requests GROUP BY minute
    ) r USING(minute) LEFT JOIN levels USING(minute)
 ), events AS (
    SELECT e.* FROM lite_account_events e,span WHERE e.account_id=aid
      AND (selected=-1 OR e.observed_at BETWEEN from_at AND to_at)
    ORDER BY observed_at DESC,e.id DESC LIMIT 300
 ), samples AS (
    SELECT DISTINCT ON (date_trunc('minute',observed_at)) observed_at,source,five_used,seven_used,five_reset,seven_reset
    FROM lite_quota_samples,span WHERE account_id=aid AND observed_at BETWEEN from_at AND to_at
      AND (observed_at<=pivot+interval '30 minutes' OR observed_at>=detected-interval '30 minutes')
    ORDER BY date_trunc('minute',observed_at),observed_at DESC
 )
 SELECT jsonb_build_object('id',s.id,'prior',prior_at,'prior_verdict',prior_verdict,'verdict',verdict,'pivot',pivot,'detected',detected,
   'incidents',coalesce((SELECT jsonb_agg(t) FROM (SELECT * FROM incidents LIMIT 100) t),'[]'),
   'metrics',(SELECT to_jsonb(m) FROM lite_window_metrics(aid,pivot) m),
   'events',coalesce((SELECT jsonb_agg(e ORDER BY e.observed_at DESC,e.id DESC) FROM events e),'[]'),
   'minutes',coalesce((SELECT jsonb_agg(m ORDER BY m.minute DESC) FROM minutes m),'[]'),
   'samples',coalesce((SELECT jsonb_agg(q ORDER BY q.observed_at DESC) FROM samples q),'[]'))
 FROM span s
$$;
