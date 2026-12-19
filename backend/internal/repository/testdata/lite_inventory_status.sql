-- Synthetic orders, jobs and quota observations only.
BEGIN;
DO $$
DECLARE
 p jsonb:=jsonb_build_object('shop','Demo','product','account','currency','CNY','source_id','status-test',
   'title','Test','quantity',1,'amount',0,'platform','manual',
   'fingerprints',jsonb_build_array(repeat('a',64)),'sealed',jsonb_build_array('demo'));
 oid bigint; uid bigint; jid bigint; aid bigint; cid bigint; row_snapshot jsonb;
 confirmed timestamptz:=now()-interval '1 hour';
 issue text;
BEGIN
 oid:=lite_record_purchase(gen_random_uuid(),p);
 SELECT id INTO STRICT uid FROM lite_stock WHERE order_id=oid AND cost=0 AND state='ready';
 SELECT id INTO STRICT cid FROM lite_cash WHERE order_id=oid AND amount=0;
 ASSERT (SELECT paid=0 AND delivered=1 FROM lite_order_summary WHERE id=oid);
 PERFORM lite_correct('correct',jsonb_build_object('cash_id',cid,'amount',100,'previous',0));
 PERFORM lite_correct('correct',jsonb_build_object('cash_id',cid,'amount',0,'previous',100));
 ASSERT (SELECT total_cost=0 FROM lite_priced_stock WHERE id=uid);
 BEGIN
   PERFORM lite_record_purchase(gen_random_uuid(),p||'{"amount":-1}');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='negative purchase accepted';
 EXCEPTION WHEN raise_exception THEN ASSERT SQLERRM LIKE '%实付金额%'; END;
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'replace',jsonb_build_object('order_id',oid,'target',uid),'inventory');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='removed command accepted';
 EXCEPTION WHEN raise_exception THEN ASSERT SQLERRM='未知操作'; END;
 ASSERT NOT (lite_book_details()->'stock'->0 ? 'replacement_for');
 PERFORM lite_run_command(gen_random_uuid(),'reserve',jsonb_build_object('unit_ids',jsonb_build_array(uid),'quantity',1),'authorization');
 SELECT id INTO STRICT jid FROM lite_authorizations WHERE unit_id=uid;
 FOREACH issue IN ARRAY ARRAY['401','login_forbidden','timeout','totp_rejected','security_check'] LOOP
   UPDATE lite_authorizations SET status='failed',phase='login_failed',reason=issue WHERE id=jid;
   ASSERT NOT EXISTS(SELECT FROM lite_current_access WHERE job_id=jid);
 END LOOP;
 UPDATE lite_authorizations SET reason='account_deactivated' WHERE id=jid;
 ASSERT EXISTS(SELECT FROM lite_current_access WHERE job_id=jid AND category='deleted' AND account_id IS NULL);
 UPDATE lite_authorizations SET reason='phone_verification_required' WHERE id=jid;
 ASSERT EXISTS(SELECT FROM lite_current_access WHERE job_id=jid AND category='verification');
 INSERT INTO accounts(name,platform,type,credentials,schedulable) VALUES('Demo','openai','oauth','{}',true) RETURNING id INTO aid;
 INSERT INTO lite_quota_samples(account_id,observed_at,source,five_used,seven_used) VALUES
   (aid,confirmed-interval '2 hours','quota',52,80),(aid,confirmed-interval '1 hour','quota',0,NULL),
   (aid,confirmed+interval '1 minute','quota',98,99);
 INSERT INTO lite_activity(occurred_at,scope,step,outcome,reason,job_id)
  VALUES(confirmed,'authorization','login_failed','failed','email_verification_required',jid);
 UPDATE lite_units SET account_id=aid,used_at=now(),reserved_at=NULL WHERE id=uid;
 UPDATE lite_authorizations SET account_id=aid,reason='email_verification_required' WHERE id=jid;
 SELECT snapshot INTO STRICT row_snapshot FROM lite_current_access WHERE account_id=aid AND category='verification';
 ASSERT (row_snapshot->>'confirmed_at')::timestamptz=confirmed;
 ASSERT row_snapshot->>'five_used'='0' AND row_snapshot->>'seven_used'='80';
 ASSERT (SELECT NOT schedulable AND status='error' FROM accounts WHERE id=aid);
 -- Historical login failures remain in the journal and cannot tag imported accounts.
 UPDATE lite_authorizations SET status='done',reason='verified',phase='login_complete' WHERE id=jid;
 ASSERT NOT EXISTS(SELECT FROM lite_current_access WHERE account_id=aid);
 UPDATE lite_authorizations SET reason='account_deactivated' WHERE id=jid;
 ASSERT NOT EXISTS(SELECT FROM lite_current_access WHERE account_id=aid);
 ASSERT EXISTS(SELECT FROM lite_activity WHERE job_id=jid AND reason='email_verification_required');
 INSERT INTO lite_authorizations(account_id,status,reason,updated_at) VALUES(aid,'failed','email_verification_required',now()+interval '1 second');
 ASSERT EXISTS(SELECT FROM lite_current_access WHERE account_id=aid AND category='verification');
 INSERT INTO lite_authorizations(account_id,status,reason,updated_at) VALUES(aid,'done','verified',now()+interval '2 seconds');
 ASSERT NOT EXISTS(SELECT FROM lite_current_access WHERE account_id=aid);
 RAISE NOTICE 'Zero-cost purchases, amount changes, explicit classification, verification hold and first-response quotas passed';
END;
$$;
ROLLBACK;
