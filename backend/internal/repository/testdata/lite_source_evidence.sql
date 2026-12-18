BEGIN;
DO $$
DECLARE
 a bigint; b bigint; phones bigint; usd bigint; first_unit bigint; second_unit bigint;
 aid bigint:=77771234; jid bigint; hid bigint; pid bigint; snap jsonb; target jsonb;
 t timestamptz:=now()-interval '3 days';
 p jsonb:='{"platform":"manual","source_id":"source-a","shop":"甲店","product":"account","quantity":1,"title":"来源核对","method":"wechat","currency":"CNY"}';
 tx jsonb:='{"payer":"personal","payee":"test","operator_name":"test","currency":"CNY","amount":700,"merchant_order":"SOURCE-1","transaction_no":"SOURCE-TX1"}';
BEGIN
 a:=lite_buy('order',p);
 b:=lite_buy('order',p||'{"source_id":"source-b","shop":"乙店"}');
 phones:=lite_buy('order',p||'{"source_id":"source-c","product":"phone","quantity":7}');
 usd:=lite_buy('order',p||'{"source_id":"source-d","product":"phone","currency":"USD"}');
 PERFORM lite_buy('pay',tx||jsonb_build_object('order_id',a));
 PERFORM lite_buy('pay',tx||jsonb_build_object('order_id',b,'transaction_no','SOURCE-TX2'));
 PERFORM lite_buy('pay',tx||jsonb_build_object('order_id',phones,'transaction_no','SOURCE-TX3'));
 PERFORM lite_buy('pay',tx||jsonb_build_object('order_id',usd,'transaction_no','SOURCE-TX4','currency','USD'));
 UPDATE lite_units SET delivered_at=t,used_at=t,void_at=t+interval '1 day',account_id=aid
   WHERE order_id=a RETURNING id INTO first_unit;
 UPDATE lite_units SET delivered_at=t,used_at=t+interval '2 days',account_id=aid
   WHERE order_id=b RETURNING id INTO second_unit;
 INSERT INTO lite_account_events(account_id,observed_at,kind,source,after_value)
 VALUES(aid,t-interval '1 second','check','system','degraded'),(aid,t,'check','system','degraded'),
   (aid,t+interval '1 day','account','local','removed'),(aid,t+interval '2 days','account','local','removed'),
   (aid,t+interval '49 hours','account','local','upstream_removed');
 UPDATE lite_units SET delivered_at=t-interval '1 day',used_at=t+delta,account_id=CASE WHEN ordinal<>5 THEN aid END
 FROM (VALUES(1,interval '-1 second'),(2,interval '1 day -1 microsecond'),(3,interval '1 day'),
   (4,interval '2 days'),(5,interval '2 days'),(6,interval '1 day'),(7,interval '2 days 1 hour')) v(n,delta)
 WHERE order_id=phones AND ordinal=n;
 UPDATE lite_units SET delivered_at=t,used_at=t,account_id=aid WHERE order_id=usd;
 INSERT INTO lite_authorizations(unit_id,account_id,status) VALUES(second_unit,aid,'done') RETURNING id INTO jid;
 INSERT INTO lite_entitlements(job_id,unit_id,state)
 SELECT jid,id,'used' FROM lite_units WHERE order_id=phones AND ordinal=6;
 -- A late billing confirmation uses the first charge time, never the follow-up.
 INSERT INTO lite_authorizations(account_id,status) VALUES(aid,'done') RETURNING id INTO jid;
 SELECT id INTO pid FROM lite_units WHERE order_id=phones AND ordinal=7;
 INSERT INTO lite_entitlements(job_id,unit_id,state) VALUES(jid,pid,'used') RETURNING id INTO hid;
 INSERT INTO lite_phone_reviews(hold_id,merchant_id,billing,delivery,reason,occurred_at)
 SELECT hid,merchant_id,'used','missing','timeout',t+interval '2 hours' FROM lite_orders WHERE id=phones;
 INSERT INTO lite_phone_reviews(hold_id,merchant_id,billing,delivery,reason,occurred_at)
 SELECT hid,merchant_id,'used','received','manual_review',t+interval '50 hours' FROM lite_orders WHERE id=phones;
 snap:=lite_book_details();
 IF snap->'source_history'->first_unit::text IS DISTINCT FROM jsonb_build_object('degraded_at',t)
   OR snap->'source_history'->second_unit::text IS DISTINCT FROM
     jsonb_build_object('removed_at',t+interval '2 days','upstream_at',t+interval '49 hours')
 THEN RAISE EXCEPTION 'source event attribution %',snap->'source_history'; END IF;
 SELECT jsonb_agg(snap->'phone_attribution'->id::text->'target_unit' ORDER BY ordinal) INTO target
   FROM lite_units WHERE order_id=phones;
 IF target IS DISTINCT FROM jsonb_build_array(NULL,first_unit,NULL,second_unit,NULL,second_unit,first_unit)
   OR (SELECT reason FROM lite_phone_attribution WHERE unit_id=(SELECT id FROM lite_units WHERE order_id=usd)) IS DISTINCT FROM 'currency'
   OR (SELECT charged_at FROM lite_phone_attribution WHERE unit_id=pid) IS DISTINCT FROM t+interval '2 hours'
 THEN RAISE EXCEPTION 'phone attribution %',snap->'phone_attribution'; END IF;
 RAISE NOTICE 'source changes, exact boundaries, task, delayed charge and currency passed';
END;$$;
ROLLBACK;
