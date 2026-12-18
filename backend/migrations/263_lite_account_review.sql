-- Explicit outcomes only. An inconclusive check never starts or ends a run.
CREATE INDEX lite_events_checks ON lite_account_events(account_id,observed_at DESC,id DESC)
    WHERE kind='check' AND after_value IN ('healthy','degraded');
CREATE INDEX lite_events_quota_result ON lite_account_events(account_id,id DESC) WHERE kind='quota_query';
CREATE VIEW lite_check_pairs AS
SELECT account_id,id,observed_at,source,after_value AS verdict,detail,
    lag(observed_at) OVER w AS prior_at,lag(after_value) OVER w AS prior_verdict,
    lag(detail) OVER w AS prior_detail,lag(source) OVER w AS prior_source
FROM lite_account_events WHERE kind='check' AND after_value IN ('healthy','degraded')
WINDOW w AS (PARTITION BY account_id ORDER BY observed_at,id);

-- Use complete minutes only. A peak observed after the last healthy check must
-- not leak into the baseline. Null is different from sampled zero consumption.
CREATE FUNCTION lite_window_metrics(aid bigint, cutoff timestamptz)
RETURNS TABLE(peak integer,starts bigint,busy_ms numeric,minutes bigint,
    five_rate numeric,seven_rate numeric,first_sample timestamptz,last_sample timestamptz)
LANGUAGE sql STABLE AS $$
 WITH samples AS (
    SELECT *,lag(five_used) OVER w AS f0,lag(seven_used) OVER w AS s0
    FROM lite_quota_samples
    WHERE account_id=aid AND observed_at BETWEEN cutoff-interval '10 minutes' AND cutoff
    WINDOW w AS (ORDER BY observed_at)
 ), q AS (
    SELECT min(observed_at) AS t0,max(observed_at) AS t1,
      CASE WHEN count(five_used)=count(*) AND count(five_reset)=count(*) AND max(five_reset)-min(five_reset)<=interval '3 seconds'
        AND min(five_reset)>max(observed_at) AND NOT coalesce(bool_or(five_used<f0),false) THEN max(five_used)-min(five_used) END AS f,
      CASE WHEN count(seven_used)=count(*) AND count(seven_reset)=count(*) AND max(seven_reset)-min(seven_reset)<=interval '3 seconds'
        AND min(seven_reset)>max(observed_at) AND NOT coalesce(bool_or(seven_used<s0),false) THEN max(seven_used)-min(seven_used) END AS s
    FROM samples
 ), l AS (
    SELECT max(peak) p,sum(starts) n,sum(busy_ms) b,count(distinct minute) m
    FROM lite_account_load WHERE account_id=aid AND minute>=date_trunc('minute',cutoff)-interval '10 minutes'
      AND minute<date_trunc('minute',cutoff)
 )
 SELECT p,n,b,m,round(f::numeric*60/nullif(extract(epoch FROM t1-t0),0),3),
    round(s::numeric*60/nullif(extract(epoch FROM t1-t0),0),3),t0,t1 FROM q CROSS JOIN l
$$;

CREATE FUNCTION lite_account_review(aid bigint, selected bigint) RETURNS jsonb LANGUAGE sql STABLE AS $$
 WITH incidents AS MATERIALIZED (
    SELECT id,observed_at,prior_at FROM lite_check_pairs WHERE account_id=aid AND verdict='degraded'
     AND prior_verdict IS DISTINCT FROM 'degraded' ORDER BY observed_at DESC,id DESC
 ), target AS (
    SELECT * FROM incidents WHERE selected=0 OR id=selected LIMIT 1
 ), bounds AS (
    SELECT coalesce(t.prior_at,t.observed_at,now()) AS pivot,
      coalesce(t.observed_at,now()) AS detected,t.prior_at,t.id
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
 SELECT jsonb_build_object('id',s.id,'prior',prior_at,'pivot',pivot,'detected',detected,
   'incidents',coalesce((SELECT jsonb_agg(t) FROM (SELECT * FROM incidents LIMIT 100) t),'[]'),
   'metrics',(SELECT to_jsonb(m) FROM lite_window_metrics(aid,pivot) m),
   'events',coalesce((SELECT jsonb_agg(e ORDER BY e.observed_at DESC,e.id DESC) FROM events e),'[]'),
   'minutes',coalesce((SELECT jsonb_agg(m ORDER BY m.minute DESC) FROM minutes m),'[]'),
   'samples',coalesce((SELECT jsonb_agg(q ORDER BY q.observed_at DESC) FROM samples q),'[]'))
 FROM span s
$$;
