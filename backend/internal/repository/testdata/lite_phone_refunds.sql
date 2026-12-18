BEGIN;
DO $$
DECLARE
 o bigint; batch bigint; j bigint; h bigint; r bigint; uid bigint; req uuid:=gen_random_uuid();
 draft jsonb:='{"platform":"manual","source_id":"phone-credit","shop":"接码测试","product":"phone","quantity":3,"title":"单份退款","method":"wechat","currency":"CNY"}';
 tx jsonb:='{"transaction_no":"PHONE-TEST","merchant_order":"PHONE-O","amount":1000,"currency":"CNY","payer":"personal","payee":"test","operator_name":"tester"}';
 p jsonb; bad jsonb; b jsonb; credits bigint[];
BEGIN
 o:=lite_buy('order',draft);
 batch:=lite_buy('order',draft||'{"product":"account"}');
 PERFORM lite_buy('pay',tx||jsonb_build_object('order_id',o));
 PERFORM lite_buy('pay',tx||jsonb_build_object('order_id',batch,'transaction_no','ACCOUNT-TEST','merchant_order','ACCOUNT-O'));
 PERFORM lite_buy('deliver',jsonb_build_object('order_id',o,'quantity',3));
 PERFORM lite_buy('deliver',jsonb_build_object('order_id',batch,'quantity',3));
 PERFORM lite_inventory('reserve',jsonb_build_object('order_id',batch,'quantity',1));
 SELECT id INTO STRICT j FROM lite_authorizations WHERE unit_id IN (SELECT id FROM lite_units WHERE order_id=batch);
 SELECT id INTO STRICT uid FROM lite_units WHERE order_id=o AND ordinal=1;
 h:=lite_entitlement('hold_phone',jsonb_build_object('job_id',j,'unit_id',uid));
 PERFORM lite_entitlement('spent_phone',jsonb_build_object('job_id',j,'hold_id',h,
  'delivery_result','missing','review_reason','no_delivery','service_ref','PHONE-TEST-01'));
 SELECT id INTO STRICT r FROM lite_phone_reviews WHERE hold_id=h;
 PERFORM lite_inventory('skip',jsonb_build_object('job_id',j));
 p:=jsonb_build_object('order_id',o,'job_id',j,'unit_id',uid,'hold_id',h,'amount',134,'previous_review',r,
  'at',clock_timestamp(),'transaction_no','REF-01','expected_refunded',0);
 FOREACH bad IN ARRAY ARRAY[jsonb_build_object('order_id',batch),jsonb_build_object('previous_review',r+1),
    jsonb_build_object('unit_id',uid+1),jsonb_build_object('job_id',j+1),
    jsonb_build_object('at',now()-interval '1 day'),'{"amount":335}'::jsonb] LOOP
   BEGIN
     PERFORM lite_run_command(gen_random_uuid(),'refund',p||bad,'finance');
     RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='bad reference, amount or time accepted';
   EXCEPTION WHEN raise_exception THEN NULL; END;
 END LOOP;
 PERFORM lite_run_command(req,'refund',p,'finance');
 PERFORM lite_run_command(req,'refund',p,'finance');
 SELECT array_agg(cost ORDER BY ordinal) INTO credits FROM lite_stock WHERE order_id=o;
 IF credits IS DISTINCT FROM ARRAY[200,333,333]::bigint[] THEN RAISE EXCEPTION 'refund spread across batch %',credits; END IF;
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'refund',p||'{"transaction_no":"STALE"}','finance');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='stale window double credit';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 PERFORM lite_run_command(gen_random_uuid(),'refund',p||'{"amount":200,"expected_refunded":134,"transaction_no":"REF-02"}','finance');
 b:=lite_book_details();
 IF (SELECT count(*) FROM jsonb_array_elements(b->'cash') c WHERE (c->>'refund_hold_id')::bigint=h AND (c->>'refund_review_id')::bigint=r)<>2
    OR (SELECT count(*) FROM lite_activity WHERE job_id=j AND step='phone_refund' AND order_id=o)<>2
    OR NOT EXISTS(SELECT FROM lite_stock WHERE id=uid AND state='used' AND cost=0)
    OR (SELECT count(*) FROM lite_phone_reviews WHERE hold_id=h)<>1
 THEN RAISE EXCEPTION 'missing charge history, wrong refund or re-issued inventory'; END IF;
 PERFORM lite_buy('refund',jsonb_build_object('order_id',o,'amount',101,'transaction_no','GENERAL-REF'));
 SELECT array_agg(cost ORDER BY ordinal) INTO credits FROM lite_stock WHERE order_id=o;
 IF credits IS DISTINCT FROM ARRAY[0,283,282]::bigint[] OR (SELECT net FROM lite_order_summary WHERE id=o)<>565
 THEN RAISE EXCEPTION 'order-wide rounding after directed refund %',credits; END IF;
 PERFORM lite_buy('refund',jsonb_build_object('order_id',o,'amount',565,'transaction_no','GENERAL-REST'));
 IF EXISTS(SELECT FROM lite_stock WHERE order_id=o AND cost<>0) OR
   (SELECT count(*) FROM lite_stock WHERE order_id=o AND state='void')<>2 THEN RAISE EXCEPTION 'full balance'; END IF;
 RAISE NOTICE 'single service refund, partial and full order adjustments, stale windows and rounding passed';
END;$$;
ROLLBACK;
