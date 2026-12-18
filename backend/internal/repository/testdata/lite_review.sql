BEGIN;
INSERT INTO lite_account_events(account_id,observed_at,kind,source,after_value) VALUES
 (17,'2026-01-01 14:28Z','check','automatic_check','healthy'),
 (17,'2026-01-01 14:29Z','check','automatic_check','inconclusive'),
 (17,'2026-01-01 14:30Z','check','automatic_check','degraded'),
 (17,'2026-01-01 14:30Z','schedule','automatic_check','degraded'),
 (17,'2026-01-01 14:32Z','check','manual_check','degraded');
INSERT INTO lite_quota_samples VALUES
 (17,'2026-01-01 14:18Z','quota',35,100,'2026-01-01 15:00Z','2026-01-01 14:20Z'),
 (17,'2026-01-01 14:28Z','business',53,2,'2026-01-01 15:00Z','2026-01-08 14:20Z');
INSERT INTO lite_account_load VALUES
 (17,'2026-01-01 14:26Z',4,5,20000,'{"4":5000}','2026-01-01 14:10Z'),
 (17,'2026-01-01 14:26Z',2,2,10000,'{"2":5000}','2026-01-01 14:26:30Z'),
 (17,'2026-01-01 14:26Z',2,2,10000,'{"2":5000}','2026-01-01 14:26:30Z'),
 (17,'2026-01-01 14:29Z',8,8,8000,'{"8":1000}','2026-01-01 14:26:30Z')
 ON CONFLICT DO NOTHING;
DO $$ DECLARE r jsonb:=lite_account_review(17,0); BEGIN
 IF NOT r @> '{"metrics":{"peak":4,"starts":7,"five_rate":1.8,"seven_rate":null},"minutes":[{"mean":0.5,"levels_ms":{"4":5000,"2":5000}}]}'
   OR jsonb_array_length(r->'incidents')<>1 OR jsonb_array_length(r->'events')<>5
   THEN RAISE EXCEPTION 'review failed %',r; END IF;
 IF lite_account_review(18,0)->'metrics'->>'peak' IS NOT NULL THEN RAISE EXCEPTION 'missing treated as zero'; END IF;
END;$$;
ROLLBACK;
