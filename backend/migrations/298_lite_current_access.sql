-- A completed manual link supersedes earlier inventory login attempts.
-- Rank all attempts first so an old failure cannot resurface after completion.
CREATE OR REPLACE VIEW lite_current_access AS
 WITH latest AS (
   SELECT DISTINCT ON (coalesce(j.account_id,-j.unit_id)) j.*
     FROM lite_authorizations j
     WHERE j.account_id IS NOT NULL OR j.unit_id IS NOT NULL
     ORDER BY coalesce(j.account_id,-j.unit_id),j.updated_at DESC,j.id DESC
 ), issues AS (
   SELECT j.*,coalesce((SELECT min(e.occurred_at) FROM lite_activity e
      WHERE e.job_id=j.id AND e.step='login_failed' AND e.reason=j.reason),j.updated_at) AS confirmed_at,
     CASE WHEN j.reason IN ('account_deleted','account_deactivated') THEN 'deleted' ELSE 'verification' END AS category
   FROM latest j
   WHERE j.status<>'done'
     AND (j.reason IN ('account_deleted','account_deactivated') OR
       (j.status<>'skipped' AND j.reason IN ('email_verification_required','phone_verification_required')))
     AND NOT EXISTS (SELECT FROM lite_upstream_deletions d WHERE d.account_id=j.account_id)
 )
 SELECT j.id AS job_id,j.account_id,j.unit_id,j.proposed_name,j.category,
   jsonb_strip_nulls(jsonb_build_object('confirmed_at',j.confirmed_at,'reason',j.reason,
     'source',CASE WHEN j.unit_id IS NULL THEN 'renew' ELSE 'login' END,
     'five_used',r.five_used,'five_at',r.five_at,'five_reset',r.five_reset,
     'seven_used',r.seven_used,'seven_at',r.seven_at,'seven_reset',r.seven_reset)) AS snapshot
 FROM issues j
 LEFT JOIN LATERAL (
   WITH readings AS MATERIALIZED (
     SELECT observed_at,five_used,seven_used,five_reset,seven_reset FROM lite_quota_samples
       WHERE account_id=j.account_id AND observed_at<=j.confirmed_at
     UNION ALL
     SELECT lite_observed_time(extra->>'codex_usage_updated_at'),
       lite_used_percent(extra->>'codex_5h_used_percent'),lite_used_percent(extra->>'codex_7d_used_percent'),
       lite_observed_time(extra->>'codex_5h_reset_at'),lite_observed_time(extra->>'codex_7d_reset_at')
       FROM accounts WHERE id=j.account_id AND lite_observed_time(extra->>'codex_usage_updated_at')<=j.confirmed_at
   )
   SELECT f.five_used,f.observed_at AS five_at,f.five_reset,s.seven_used,s.observed_at AS seven_at,s.seven_reset
     FROM (SELECT * FROM readings WHERE five_used BETWEEN 0 AND 100 ORDER BY observed_at DESC LIMIT 1) f
     FULL JOIN (SELECT * FROM readings WHERE seven_used BETWEEN 0 AND 100 ORDER BY observed_at DESC LIMIT 1) s ON true
 ) r ON true
 UNION ALL
 SELECT NULL::bigint,d.account_id,NULL::bigint,NULL::text,'deleted',d.snapshot FROM lite_upstream_deletions d;
