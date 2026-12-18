-- Synthetic accounts in an isolated database. No provider is contacted.
BEGIN;
DO $$
DECLARE
 p jsonb:=jsonb_build_object('shop','Demo','product','account','currency','CNY','source_id','queue-test','title','Test',
   'quantity',2,'amount',101,'platform','manual','fingerprints',jsonb_build_array(repeat('a',64),repeat('b',64)),
   'sealed',jsonb_build_array('sample-one','sample-two'));
 a bigint; b bigint; i bigint; k bigint; j bigint; aid bigint; r bigint;
 batch uuid:=gen_random_uuid(); payload jsonb; ver text; op text; snap jsonb;
BEGIN
 a:=lite_record_purchase(gen_random_uuid(),p);
 b:=lite_record_purchase(gen_random_uuid(),p||jsonb_build_object('fingerprints',jsonb_build_array(repeat('c',64),repeat('d',64))));
 SELECT id INTO STRICT i FROM lite_stock WHERE order_id=a AND ordinal=1;
 SELECT id INTO STRICT k FROM lite_stock WHERE order_id=b AND ordinal=2;
 UPDATE lite_units SET label='demo@example.invalid',phone_verified=true,suggested_name='Demo' WHERE id=i;
 payload:=jsonb_build_object('unit_ids',jsonb_build_array(k,i),'quantity',2);
 ASSERT lite_run_command(batch,'reserve',payload,'authorization')=2;
 ASSERT lite_run_command(batch,'reserve',payload,'authorization')=2;
 ASSERT (SELECT count(*) FROM lite_authorizations WHERE batch_id=batch)=2;
 ASSERT (SELECT count(*) FROM lite_stock WHERE state='reserved')=2;
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'reserve',jsonb_build_object('unit_ids',
     jsonb_build_array(k,(SELECT id FROM lite_stock WHERE order_id=a AND ordinal=2)),'quantity',2),'authorization');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='partially reserved stale selection';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 ASSERT (SELECT count(*) FROM lite_stock WHERE state='reserved')=2;
 SELECT id INTO STRICT j FROM lite_authorizations WHERE unit_id=k;
 FOREACH op IN ARRAY ARRAY['mark_deleted','undo_deleted','upstream_removed'] LOOP
   BEGIN
     PERFORM lite_run_command(gen_random_uuid(),op,jsonb_build_object('job_id',j),'authorization');
     RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='manual deletion accepted';
   EXCEPTION WHEN raise_exception THEN ASSERT SQLERRM='未知操作'; END;
 END LOOP;
 ASSERT (SELECT state='reserved' FROM lite_stock WHERE id=k);
 UPDATE lite_units SET label='login@example.invalid' WHERE id=k;
 ASSERT NOT lite_confirm_login_deletion('','',now(),gen_random_uuid()::text);
 ASSERT NOT lite_confirm_login_deletion('other@example.invalid','',now(),gen_random_uuid()::text);
 ASSERT NOT lite_confirm_login_deletion('login@example.invalid','',now()-interval '1 minute',gen_random_uuid()::text);
 ASSERT lite_confirm_login_deletion('login@example.invalid','',now(),gen_random_uuid()::text);
 ASSERT (SELECT state='void' FROM lite_stock WHERE id=k);
 ASSERT (SELECT reason='account_deleted' AND status='skipped' FROM lite_authorizations WHERE id=j);
 SELECT id INTO STRICT j FROM lite_authorizations WHERE unit_id=i AND proposed_name='Demo';
 INSERT INTO accounts(name,platform,type,credentials,schedulable)
 VALUES('Demo','openai','oauth','{"email":"wrong@example.invalid","chatgpt_account_id":"test-id","access_token":"demo"}',false) RETURNING id INTO aid;
 BEGIN
   PERFORM lite_inventory('bind',jsonb_build_object('job_id',j,'account_id',aid));
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='accepted wrong identity';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 UPDATE accounts SET credentials=credentials||'{"email":"demo@example.invalid"}'::jsonb WHERE id=aid;
 PERFORM lite_inventory('bind',jsonb_build_object('job_id',j,'account_id',aid));
 ASSERT (SELECT account_id=aid AND order_id=a AND state='used' FROM lite_stock WHERE id=i);
 ASSERT NOT EXISTS(SELECT FROM lite_entitlements);
 UPDATE accounts SET status='error',error_message='HTTP 401 · 上游认证失败，请重新查询额度或重新授权' WHERE id=aid;
 UPDATE accounts SET status='error',error_message='HTTP 401 · 上游认证失败，请重新查询额度或重新授权' WHERE id=aid;
 SELECT id INTO STRICT r FROM lite_authorizations WHERE account_id=aid AND unit_id IS NULL AND status='renew';
 UPDATE lite_authorizations SET status='checking',attempts=1 WHERE id=r;
 ASSERT NOT lite_confirm_upstream_deletion(r,1,'stale',gen_random_uuid()::text);
 ASSERT (SELECT status='verify' FROM lite_authorizations WHERE id=r);
 ASSERT NOT EXISTS(SELECT FROM lite_upstream_deletions);
 UPDATE lite_authorizations SET status='waiting' WHERE id=r;
 UPDATE accounts SET credentials=credentials||'{"access_token":"rotated"}'::jsonb WHERE id=aid;
 ASSERT (SELECT count(*) FROM lite_authorizations WHERE account_id=aid AND status='verify')=1;
 UPDATE accounts SET status='active',error_message='' WHERE id=aid;
 ASSERT (SELECT NOT schedulable FROM accounts WHERE id=aid);
 ASSERT NOT EXISTS(SELECT FROM lite_authorizations WHERE account_id=aid AND status NOT IN ('done','skipped'));
 INSERT INTO lite_quota_samples(account_id,observed_at,source,five_used,seven_used,five_reset)
   VALUES(aid,now()-interval '8 days','quota',91,62,now()-interval '7 days'),
   (aid,now()-interval '1 hour','quota',0,NULL,now()+interval '2 hours');
 UPDATE accounts SET status='error',error_message='HTTP 401 · 上游认证失败，请重新查询额度或重新授权' WHERE id=aid;
 SELECT id INTO STRICT r FROM lite_authorizations WHERE account_id=aid AND status='renew';
 UPDATE lite_authorizations SET status='checking',attempts=2 WHERE id=r;
 SELECT encode(sha256(convert_to('rotated','UTF8')),'hex') INTO ver;
 ASSERT NOT lite_confirm_upstream_deletion(r,1,ver,gen_random_uuid()::text);
 ASSERT lite_confirm_upstream_deletion(r,2,ver,gen_random_uuid()::text);
 ASSERT (SELECT status='error' AND error_message='上游账号已删除' AND NOT schedulable FROM accounts WHERE id=aid);
 SELECT snapshot INTO STRICT snap FROM lite_upstream_deletions WHERE account_id=aid;
 ASSERT snap->>'five_used'='0' AND snap->>'seven_used'='62' AND snap->>'source'='renew';
 ASSERT NOT lite_confirm_upstream_deletion(r,2,ver,gen_random_uuid()::text);
 UPDATE accounts SET status='active',error_message='',schedulable=true WHERE id=aid;
 ASSERT (SELECT status='error' AND NOT schedulable FROM accounts WHERE id=aid);
 ASSERT (SELECT count(*) FROM lite_account_events WHERE account_id=aid AND after_value='upstream_removed' AND source='system')=1;
 UPDATE accounts SET deleted_at=now() WHERE id=aid;
 ASSERT (SELECT upstream_at IS NOT NULL AND removed_at IS NOT NULL FROM lite_account_names WHERE id=aid);
 ASSERT (SELECT snapshot=snap FROM lite_upstream_deletions WHERE account_id=aid);
 INSERT INTO accounts(name,platform,type,credentials) VALUES('Direct','openai','oauth',
   '{"email":"direct@example.invalid","chatgpt_account_id":"direct"}') RETURNING id INTO aid;
 ASSERT NOT lite_confirm_login_deletion('direct@example.invalid','different',now(),gen_random_uuid()::text);
 ASSERT lite_confirm_login_deletion('direct@example.invalid','direct',now(),gen_random_uuid()::text);
 ASSERT (SELECT snapshot->>'source'='login' AND NOT snapshot?'five_used' FROM lite_upstream_deletions WHERE account_id=aid);
 RAISE NOTICE 'Queue, identity, 401, explicit deletion, quota snapshots and local removal passed';
END;
$$;
ROLLBACK;
