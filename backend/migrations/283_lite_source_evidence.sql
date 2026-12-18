-- A source owns observations in [activation, replacement). A correction
-- changes the owner of that interval, never the event journal itself.
CREATE INDEX lite_source_events ON lite_account_events(account_id,observed_at,id)
 WHERE (kind='check' AND after_value='degraded')
    OR (kind='account' AND after_value IN ('removed','upstream_removed'));
CREATE INDEX lite_auth_transitions ON lite_account_events(account_id,observed_at DESC,id DESC)
 WHERE kind='auth' AND after_value IN ('401','error','active');

CREATE VIEW lite_source_history AS
 SELECT u.id AS unit_id,
   min(e.observed_at) FILTER (WHERE e.after_value='degraded') AS degraded_at,
   min(e.observed_at) FILTER (WHERE e.after_value='removed') AS removed_at,
   min(e.observed_at) FILTER (WHERE e.after_value='upstream_removed') AS upstream_at
 FROM lite_units u JOIN lite_orders o ON o.id=u.order_id AND o.product='account'
 JOIN lite_account_events e ON e.account_id=u.account_id AND e.observed_at>=u.used_at
   AND (u.void_at IS NULL OR e.observed_at<u.void_at)
   AND ((e.kind='check' AND e.after_value='degraded')
     OR (e.kind='account' AND e.after_value IN ('removed','upstream_removed')))
 GROUP BY u.id;

-- A charge can precede completion of its own authorization. Without that
-- explicit link only the source active at the time of consumption qualifies.
-- Compare timestamps here so that sub-millisecond boundaries survive.
CREATE VIEW lite_phone_attribution AS
 SELECT p.id AS unit_id,coalesce(r.occurred_at,p.used_at) AS charged_at,
   CASE WHEN s.currency=o.currency THEN s.id END AS target_unit,
   CASE WHEN p.account_id IS NULL THEN 'no_owner'
        WHEN s.id IS NULL THEN 'no_source'
        WHEN s.currency<>o.currency THEN 'currency'
        WHEN s.id=j.unit_id THEN 'task' ELSE 'time' END AS reason
 FROM lite_units p JOIN lite_orders o ON p.order_id=o.id AND o.product='phone'
 LEFT JOIN lite_entitlements h ON h.unit_id=p.id AND h.state='used'
 LEFT JOIN lite_authorizations j ON j.id=h.job_id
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

CREATE OR REPLACE FUNCTION lite_book_details() RETURNS jsonb LANGUAGE sql STABLE AS $$
 SELECT lite_book_records()||jsonb_build_object(
   'purchase_sets',coalesce((SELECT jsonb_object_agg(order_id,first_order) FROM lite_purchase_sets),'{}'),
   'source_history',coalesce((SELECT jsonb_object_agg(unit_id,jsonb_strip_nulls(to_jsonb(s)-'unit_id'))
      FROM lite_source_history s),'{}'),
   'phone_attribution',coalesce((SELECT jsonb_object_agg(unit_id,to_jsonb(p)-'unit_id')
      FROM lite_phone_attribution p),'{}'))
$$;

-- Authentication is a state transition, not a daily check. Only a later
-- active transition clears the failure. Keep the 24-hour audio window.
CREATE OR REPLACE FUNCTION lite_capture_week() RETURNS integer LANGUAGE plpgsql AS $$
DECLARE n int;
BEGIN
 WITH due AS MATERIALIZED (
   SELECT u.id,u.account_id,u.used_at,u.void_at,u.used_at+interval '168 hours' AS cutoff
   FROM lite_units u JOIN lite_orders o ON o.id=u.order_id
   WHERE u.used_at<=now()-interval '168 hours' AND o.product='account' AND u.account_id IS NOT NULL
     AND NOT EXISTS(SELECT FROM lite_week_snapshots WHERE unit_id=u.id)
   FOR UPDATE OF u SKIP LOCKED
 )
 INSERT INTO lite_week_snapshots(unit_id,as_of,verdict,event_id)
 SELECT u.id,u.cutoff,
   CASE WHEN removal.after_value='upstream_removed' THEN 'abnormal'
        WHEN removal.id IS NOT NULL OR u.void_at<=u.cutoff THEN 'unknown'
        WHEN auth.after_value IN ('401','error') THEN 'abnormal'
        WHEN audio.after_value='degraded' THEN 'abnormal'
        WHEN audio.after_value='healthy' THEN 'healthy'
        ELSE 'unknown' END,
   coalesce(removal.id,CASE WHEN auth.after_value IN ('401','error') THEN auth.id END,audio.id,unclear.id)
 FROM due u
 LEFT JOIN LATERAL (
   SELECT id,after_value FROM lite_account_events WHERE account_id=u.account_id AND kind='account'
     AND after_value IN ('removed','upstream_removed') AND observed_at BETWEEN u.used_at AND u.cutoff
     AND (u.void_at IS NULL OR observed_at<u.void_at)
   ORDER BY observed_at DESC,id DESC LIMIT 1
 ) removal ON true
 LEFT JOIN LATERAL (
   SELECT id,after_value FROM lite_account_events WHERE account_id=u.account_id AND kind='auth'
     AND after_value IN ('401','error','active') AND observed_at BETWEEN u.used_at AND u.cutoff
   ORDER BY observed_at DESC,id DESC LIMIT 1
 ) auth ON u.void_at IS NULL OR u.void_at>u.cutoff
 LEFT JOIN LATERAL (
   SELECT id,after_value FROM lite_account_events WHERE account_id=u.account_id AND kind='check'
     AND after_value IN ('healthy','degraded') AND observed_at BETWEEN u.cutoff-interval '24 hours' AND u.cutoff
   ORDER BY observed_at DESC,id DESC LIMIT 1
 ) audio ON u.void_at IS NULL OR u.void_at>u.cutoff
 LEFT JOIN LATERAL (
   SELECT id FROM lite_account_events WHERE account_id=u.account_id AND kind='check'
     AND after_value='inconclusive' AND observed_at BETWEEN u.cutoff-interval '24 hours' AND u.cutoff
   ORDER BY observed_at DESC,id DESC LIMIT 1
 ) unclear ON audio.id IS NULL AND (u.void_at IS NULL OR u.void_at>u.cutoff)
 ON CONFLICT DO NOTHING;
 GET DIAGNOSTICS n=ROW_COUNT;
 RETURN n;
END;
$$;
