BEGIN;
DO $$
DECLARE
 o bigint; snap jsonb; again integer; test_id bigint:=77770000; cutoff timestamptz:=now()-interval '1 day';
BEGIN
 o:=lite_buy('order','{"platform":"manual","source_id":"test-week","shop":"测试来源","product":"account","quantity":9,"title":"七日核对","method":"wechat","currency":"CNY"}');
 PERFORM lite_buy('pay',jsonb_build_object('order_id',o,'at',now()-interval '10 days','merchant_order','DEMO-WEEK',
   'amount',1100,'transaction_no','DEMO-WEEK-TX','currency','CNY','payer','personal','payee','test','operator_name','test'));
 UPDATE lite_units SET delivered_at=now()-interval '9 days',used_at=cutoff-interval '168 hours',account_id=test_id+ordinal WHERE order_id=o;
 INSERT INTO lite_account_events(account_id,observed_at,kind,source,after_value)
 SELECT test_id+n,cutoff-delta*interval '1 minute',kind,'system',result
 FROM (VALUES
   (1,90,'check','healthy'),(1,40,'auth','renewed'),(1,5,'check','inconclusive'),
   (2,100,'check','healthy'),(2,80,'auth','401'),(2,20,'auth','renewed'),
   (3,90,'check','healthy'),(3,60,'auth','401'),(3,40,'auth','active'),(3,20,'schedule','manual'),
   (4,40,'check','inconclusive'),(4,20,'auth','renewed'),
   (5,1441,'check','healthy'),(5,10,'5h','exhausted'),
   (6,60,'check','healthy'),(6,30,'account','removed'),
   (7,3000,'account','removed'),(7,1700,'account','upstream_removed'),
   (8,1440,'check','degraded'),(8,10,'auth','active'),(8,-5,'check','healthy'),
   (9,0,'check','healthy'),(9,-10,'account','removed')
 ) v(n,delta,kind,result);
 PERFORM lite_capture_week();
 SELECT jsonb_agg(verdict ORDER BY u.ordinal) INTO snap FROM lite_units u JOIN lite_week_snapshots w ON w.unit_id=u.id WHERE u.order_id=o;
 IF snap IS DISTINCT FROM '["healthy","abnormal","healthy","unknown","unknown","unknown","abnormal","abnormal","healthy"]'::jsonb
 THEN RAISE EXCEPTION 'incorrect seventh day evidence %',snap; END IF;
 INSERT INTO lite_account_events(account_id,observed_at,kind,source,after_value) VALUES(test_id+1,cutoff,'check','system','degraded');
 again:=lite_capture_week();
 IF again<>0 OR NOT EXISTS(SELECT FROM lite_week_snapshots w JOIN lite_units u ON u.id=w.unit_id
   WHERE u.order_id=o AND u.ordinal=1 AND w.verdict='healthy' AND lite_book_details()->'week_details'->(u.id::text)->>'result'='healthy')
 THEN RAISE EXCEPTION 'rewrote existing review'; END IF;
 RAISE NOTICE 'nine seven-day outcomes, evidence and frozen verdicts passed';
END;$$;
ROLLBACK;
