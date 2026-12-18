BEGIN;
DO $$
DECLARE aid bigint;v jsonb;
BEGIN
 INSERT INTO accounts(name,platform,type,credentials) VALUES('analysis','openai','oauth','{}') RETURNING id INTO aid;
 INSERT INTO lite_account_events(account_id,kind,observed_at,source,after_value,detail)
 SELECT aid,'check','2026-01-01 14:00Z'::timestamptz+interval '2 minutes'*i,'automatic_check',
    CASE WHEN i<3 THEN 'healthy' ELSE 'degraded' END,'{"model":"demo","version":1,"interval_minutes":2}' FROM generate_series(1,4) i;
 v:=lite_analysis('2026-01-01','2026-01-02',aid,-1,0);
 IF jsonb_array_length(v->'rows')<>4 OR (SELECT count(*) FROM jsonb_array_elements(v->'rows') e WHERE e->>'coverage'='paired')<>2 OR
    (SELECT count(*) FROM jsonb_array_elements(v->'rows') e WHERE e->>'coverage'='paired' AND e->>'verdict'='degraded')<>1 THEN RAISE EXCEPTION 'comparison windows %',v; END IF;
END;$$;
ROLLBACK;
