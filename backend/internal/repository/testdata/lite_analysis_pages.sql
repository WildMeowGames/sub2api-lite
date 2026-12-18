BEGIN;
DO $$
DECLARE
 aid bigint; o bigint; mid bigint; v jsonb; w jsonb; cursor_id bigint; normal_id bigint;
 base timestamptz:='2026-02-01 14:00:00Z';
 meta jsonb:='{"model":"demo","version":1,"interval_minutes":2}';
BEGIN
 INSERT INTO accounts(name,platform,type,credentials) VALUES('sample','openai','oauth','{}') RETURNING id INTO aid;
 o:=lite_buy('order','{"platform":"manual","source_id":"test-analysis","shop":"来源甲","product":"account","quantity":1,"title":"样本","method":"wechat","currency":"CNY"}');
 SELECT merchant_id INTO mid FROM lite_orders WHERE id=o;
 INSERT INTO lite_units(order_id,ordinal,account_id,delivered_at,used_at) VALUES(o,1,aid,base,base+interval '1 minute');
 INSERT INTO lite_account_events(account_id,kind,observed_at,source,after_value,detail)
 SELECT aid,'check',base+n*interval '1 minute',src,result,meta||diff FROM (VALUES
   (0,'automatic_check','healthy','{}'::jsonb),
   (2,'automatic_check','healthy','{}'),(4,'automatic_check','healthy','{}'),
   (5,'automatic_check','inconclusive','{}'),(6,'automatic_check','degraded','{}'),
   (8,'automatic_check','degraded','{}'),(10,'manual_check','healthy','{}'),
   (12,'automatic_check','healthy','{}'),(14,'automatic_check','healthy','{"version":2}'),
   (22,'automatic_check','healthy','{"version":2}'),(24,'automatic_check','degraded','{"version":2}')
 ) v(n,src,result,diff);
 INSERT INTO lite_account_load VALUES (aid,base,4,5,1000,'{}',base),(aid,base+interval '3 min',12,14,1000,'{}',base);
 INSERT INTO lite_quota_samples VALUES
   (aid,base-interval '8 min','quota',35,99,base+interval '5 hours',base),
   (aid,base+interval '2 min','business',53,1,base+interval '5 hours',base+interval '7 days');
 v:=lite_analysis(base,base+interval '1 hour',aid,mid,o);
 IF (SELECT jsonb_agg(e->>'coverage' ORDER BY e->>'observed_at') FROM jsonb_array_elements(v->'rows') e)
    IS DISTINCT FROM '["different","paired","gap","ongoing","manual","manual","different","gap","paired"]'::jsonb
   OR (v->>'uncertain')::int<>1 THEN RAISE EXCEPTION 'source or coverage mismatch %',v; END IF;
 SELECT id INTO normal_id FROM lite_account_events WHERE account_id=aid AND observed_at=base+interval '4 min';
 w:=lite_account_review(aid,normal_id);
 IF w->>'verdict' IS DISTINCT FROM 'healthy' OR (w->>'id')::bigint IS DISTINCT FROM normal_id
    OR NOT w @> '{"metrics":{"peak":4,"starts":5,"five_rate":1.8,"seven_rate":null}}' THEN
    RAISE EXCEPTION 'wrong control window %',w; END IF;
 IF jsonb_array_length(lite_analysis(base,base+interval '1 hour',aid,-1,0)->'rows')<>1 THEN
   RAISE EXCEPTION 'misattributed sample prior to activation'; END IF;
 INSERT INTO lite_account_events(account_id,kind,observed_at,source,after_value,detail)
 SELECT aid,'check',base+interval '2 hours'+interval '2 minutes'*(i/2),'automatic_check','healthy',meta
 FROM generate_series(1,5003) i;
 v:=lite_analysis(base+interval '2 hours',base+interval '9 days',aid,mid,o);
 cursor_id:=(v->'rows'->-1->>'id')::bigint;
 IF NOT (v->>'truncated')::boolean OR jsonb_array_length(v->'rows')<>5000 THEN RAISE EXCEPTION 'first page'; END IF;
 w:=lite_analysis_page(base+interval '2 hours',base+interval '9 days',aid,mid,o,cursor_id);
 IF (w->>'truncated')::boolean OR jsonb_array_length(w->'rows')<>3 OR (w->'rows'->0->>'id')::bigint>=cursor_id
    OR (SELECT count(DISTINCT e->>'id') FROM jsonb_array_elements((v->'rows')||(w->'rows')) e)<>5003
    THEN RAISE EXCEPTION 'lost or repeated rows across timestamp ties'; END IF;
 RAISE NOTICE 'source changes, controls, missing checks, manual retests, quota reset, 5003 paginated samples passed';
END;$$;
ROLLBACK;
