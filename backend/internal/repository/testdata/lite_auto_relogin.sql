-- Synthetic credentials and local SQL only. Never contact a provider.
BEGIN;
DO $$
DECLARE
 p jsonb:=jsonb_build_object('shop','Relogin Demo','product','account','currency','CNY','source_id','relogin-test',
   'title','Test','quantity',7,'amount',1703,'platform','manual',
   'fingerprints',jsonb_build_array(repeat('1',64),repeat('2',64),repeat('3',64),repeat('4',64),repeat('5',64),repeat('6',64),repeat('7',64)),
   'sealed',jsonb_build_array('one','two','three','four','five','six','seven'));
 oid bigint; u bigint[]; ids bigint[]:='{}'; aid bigint; jid bigint; total bigint; i integer;
 k record; ver text; creds jsonb; request uuid; first_use timestamptz; snap jsonb;
BEGIN
 oid:=lite_record_purchase(gen_random_uuid(),p);
 SELECT array_agg(id ORDER BY ordinal) INTO u FROM lite_units WHERE order_id=oid;
 UPDATE lite_units SET label='relogin-'||ordinal||'@example.invalid',suggested_name='Relogin-'||ordinal WHERE order_id=oid;
 FOR i IN 1..4 LOOP
   creds:=jsonb_build_object('email','relogin-'||i||'@example.invalid','chatgpt_account_id','relogin-upstream-'||i,
     'access_token','rejected-'||i,'refresh_token','refresh-'||i);
   INSERT INTO accounts(name,platform,type,credentials) VALUES('Original-'||i,'openai','oauth',creds) RETURNING id INTO aid;
   ids:=array_append(ids,aid);
   UPDATE lite_units SET account_id=aid,used_at=now()-interval '1 day' WHERE id=u[i];
 END LOOP;
 SELECT count(*) INTO total FROM accounts;
 SELECT used_at INTO first_use FROM lite_units WHERE id=u[1];
 UPDATE accounts SET schedulable=false,disabled_at=now()-interval '1 day',disable_reason='manual' WHERE id=ids[1];
 INSERT INTO lite_quota_samples(account_id,observed_at,source,five_used,seven_used)
   VALUES(ids[1],now()-interval '1 hour','quota',23,81),(ids[2],now()-interval '1 hour','quota',53,67);
 UPDATE accounts SET status='error',error_message='HTTP 401 · 上游认证失败，请重新查询额度或重新授权' WHERE id=ids[1];
 SELECT id INTO STRICT jid FROM lite_authorizations WHERE account_id=ids[1] AND status='renew';
 ver:=encode(sha256(convert_to('rejected-1','UTF8')),'hex');
 UPDATE lite_authorizations SET status='checking',attempts=1,phase='renew_start' WHERE id=jid;
 PERFORM lite_schedule_relogin(jid,1,ver,gen_random_uuid()::text);
 ASSERT (SELECT status='login' AND phase='login_queued' AND unit_id IS NULL FROM lite_authorizations WHERE id=jid);
 SELECT * INTO STRICT k FROM lite_claim_login();
 ASSERT k.job_id=jid AND k.account_id=ids[1] AND k.source_id=u[1] AND k.version=ver AND k.sealed='one';
 ASSERT lite_fail_login(jid,k.attempt,'network',k.trace,k.version,30);
 ASSERT (SELECT status='login' AND retry_count=1 AND retry_at>now() FROM lite_authorizations WHERE id=jid);
 ASSERT NOT EXISTS(SELECT FROM lite_current_access WHERE account_id=ids[1]);
 ASSERT NOT EXISTS(SELECT FROM lite_claim_login());
 UPDATE lite_authorizations SET retry_at=now()-interval '1 second' WHERE id=jid;
 SELECT * INTO STRICT k FROM lite_claim_login();
 ASSERT k.attempt=3 AND k.retries=1;
 creds:=jsonb_build_object('email','relogin-1@example.invalid','chatgpt_account_id','relogin-upstream-1',
   'access_token','renewed-1','refresh_token','next-refresh-1');
 BEGIN
   PERFORM lite_complete_relogin(jid,k.attempt,k.trace,creds||'{"chatgpt_account_id":"wrong"}',k.version,u[1]);
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='accepted a different identity';
 EXCEPTION WHEN raise_exception THEN ASSERT SQLERRM='登录身份与原账号不一致'; END;
 ASSERT lite_complete_relogin(jid,k.attempt,k.trace,creds,k.version,u[1])=ids[1];
 ASSERT (SELECT count(*)=total FROM accounts);
 ASSERT (SELECT name='Original-1' AND NOT schedulable AND disable_reason='manual' AND disabled_at IS NOT NULL
   AND credentials=creds AND status='active' AND error_message='' FROM accounts WHERE id=ids[1]);
 ASSERT (SELECT account_id=ids[1] AND used_at=first_use AND order_id=oid FROM lite_units WHERE id=u[1]);
 ASSERT (SELECT paid=1703 FROM lite_order_summary WHERE id=oid);
 ASSERT (SELECT sum(total_cost)=1703 FROM lite_priced_stock WHERE order_id=oid);
 -- An import during a running login must supersede both success and failure.
 UPDATE accounts SET status='error',error_message='HTTP 401 · 上游认证失败，请重新查询额度或重新授权' WHERE id=ids[1];
 SELECT id INTO STRICT jid FROM lite_authorizations WHERE account_id=ids[1] AND status='renew';
 UPDATE lite_authorizations SET status='checking',attempts=1,phase='renew_start' WHERE id=jid;
 ver:=encode(sha256(convert_to('renewed-1','UTF8')),'hex');
 PERFORM lite_schedule_relogin(jid,1,ver,gen_random_uuid()::text);
 SELECT * INTO STRICT k FROM lite_claim_login();
 UPDATE accounts SET credentials=credentials||'{"access_token":"imported-newer"}' WHERE id=ids[1];
 ASSERT lite_complete_relogin(jid,k.attempt,k.trace,creds,k.version,u[1])=0;
 ASSERT NOT lite_fail_login(jid,k.attempt,'account_deactivated',k.trace,k.version,0);
 ASSERT (SELECT credentials->>'access_token'='imported-newer' FROM accounts WHERE id=ids[1]);
 ASSERT NOT EXISTS(SELECT FROM lite_current_access WHERE account_id=ids[1]);
 UPDATE accounts SET status='active',error_message='' WHERE id=ids[1];
 -- Select everything directly. Logged-in, banned and verification rows are skipped.
 PERFORM lite_save_deleted_account(ids[3],'login');
 INSERT INTO lite_authorizations(account_id,status,reason,phase)
   VALUES(ids[4],'failed','phone_verification_required','login_failed');
 DELETE FROM lite_delivery_items WHERE unit_id=u[6];
 UPDATE lite_units SET void_at=now() WHERE id=u[7];
 request:=gen_random_uuid();
 ASSERT lite_queue_inventory_login(request,jsonb_build_object('unit_ids',to_jsonb(u)))=1;
 ASSERT lite_queue_inventory_login(request,jsonb_build_object('unit_ids',to_jsonb(u)))=1;
 ASSERT (SELECT state='reserved' FROM lite_stock WHERE id=u[5]);
 ASSERT (SELECT status='failed' AND reason='login_credentials_missing' FROM lite_authorizations WHERE unit_id=u[6]);
 SELECT * INTO STRICT k FROM lite_claim_login();
 ASSERT k.source_id=u[5] AND k.account_id=0;
 ASSERT lite_fail_login(k.job_id,k.attempt,'account_deleted',k.trace,k.version,0);
 ASSERT (SELECT state='void' FROM lite_stock WHERE id=u[5]);
 ASSERT EXISTS(SELECT FROM lite_current_access WHERE unit_id=u[5] AND category='deleted');
 -- Email verification is distinct from TOTP and preserves the last quota snapshot.
 UPDATE accounts SET status='error',error_message='HTTP 401 · 上游认证失败，请重新查询额度或重新授权' WHERE id=ids[1];
 SELECT id INTO STRICT jid FROM lite_authorizations WHERE account_id=ids[1] AND status='renew';
 UPDATE lite_authorizations SET status='checking',attempts=1,phase='renew_start' WHERE id=jid;
 ver:=encode(sha256(convert_to('imported-newer','UTF8')),'hex');
 PERFORM lite_schedule_relogin(jid,1,ver,gen_random_uuid()::text);
 SELECT * INTO STRICT k FROM lite_claim_login();
 ASSERT lite_fail_login(jid,k.attempt,'email_verification_required',k.trace,k.version,0);
 SELECT snapshot INTO STRICT snap FROM lite_current_access WHERE account_id=ids[1] AND category='verification';
 ASSERT snap->>'reason'='email_verification_required' AND snap->>'five_used'='23' AND snap->>'seven_used'='81';
 ASSERT lite_queue_inventory_login(gen_random_uuid(),jsonb_build_object('unit_ids',jsonb_build_array(u[1])))=0;
 -- A plain 403 or rejected TOTP cannot classify an account as banned.
 UPDATE accounts SET status='error',error_message='HTTP 401 · 上游认证失败，请重新查询额度或重新授权' WHERE id=ids[2];
 SELECT id INTO STRICT jid FROM lite_authorizations WHERE account_id=ids[2] AND status='renew';
 UPDATE lite_authorizations SET status='checking',attempts=1,phase='renew_start' WHERE id=jid;
 ver:=encode(sha256(convert_to('rejected-2','UTF8')),'hex');
 PERFORM lite_schedule_relogin(jid,1,ver,gen_random_uuid()::text);
 SELECT * INTO STRICT k FROM lite_claim_login();
 ASSERT lite_fail_login(jid,k.attempt,'login_forbidden',k.trace,k.version,0);
 ASSERT NOT EXISTS(SELECT FROM lite_current_access WHERE account_id=ids[2]);
 ASSERT lite_queue_inventory_login(gen_random_uuid(),jsonb_build_object('unit_ids',jsonb_build_array(u[2])))=1;
 SELECT * INTO STRICT k FROM lite_claim_login();
 ASSERT lite_fail_login(jid,k.attempt,'totp_rejected',k.trace,k.version,0);
 ASSERT NOT EXISTS(SELECT FROM lite_current_access WHERE account_id=ids[2]);
 ASSERT lite_queue_inventory_login(gen_random_uuid(),jsonb_build_object('unit_ids',jsonb_build_array(u[2])))=1;
 SELECT * INTO STRICT k FROM lite_claim_login();
 ASSERT lite_fail_login(jid,k.attempt,'account_deactivated',k.trace,k.version,0);
 SELECT snapshot INTO STRICT snap FROM lite_current_access WHERE account_id=ids[2] AND category='deleted';
 ASSERT snap->>'reason'='account_deactivated' AND snap->>'five_used'='53' AND snap->>'seven_used'='67';
 ASSERT (SELECT NOT schedulable AND status='error' FROM accounts WHERE id=ids[2]);
 ASSERT lite_queue_inventory_login(gen_random_uuid(),jsonb_build_object('unit_ids',to_jsonb(u)))=0;
 -- This fixture was held for phone verification. A subsequent 401 may only
 -- create a new renewal after its successful manual sign-in.
 UPDATE lite_authorizations SET status='done',reason='verified',phase='login_complete'
   WHERE account_id=ids[4] AND status='failed' AND reason='phone_verification_required';
 UPDATE accounts SET status='active',error_message='',credentials=credentials||'{"access_token":"verified-4"}' WHERE id=ids[4];
 ASSERT NOT EXISTS(SELECT FROM lite_current_access WHERE account_id=ids[4]);
 -- A structured deactivation from token renewal carries the same classification.
 UPDATE accounts SET status='error',error_message='HTTP 401 · 上游认证失败，请重新查询额度或重新授权' WHERE id=ids[4];
 SELECT id INTO STRICT jid FROM lite_authorizations WHERE account_id=ids[4] AND unit_id IS NULL AND status='renew';
 UPDATE lite_authorizations SET status='checking',attempts=1,phase='renew_start' WHERE id=jid;
 ver:=encode(sha256(convert_to('verified-4','UTF8')),'hex');
 ASSERT NOT lite_confirm_upstream_deletion(jid,1,'stale',gen_random_uuid()::text,'account_deactivated');
 ASSERT NOT EXISTS(SELECT FROM lite_upstream_deletions WHERE account_id=ids[4]);
 UPDATE lite_authorizations SET status='checking',attempts=2,phase='renew_start' WHERE id=jid;
 ASSERT lite_confirm_upstream_deletion(jid,2,ver,gen_random_uuid()::text,'account_deactivated');
 ASSERT EXISTS(SELECT FROM lite_current_access WHERE account_id=ids[4] AND category='deleted' AND snapshot->>'reason'='account_deactivated');
 ASSERT (SELECT count(*)=total FROM accounts);
 RAISE NOTICE 'Automatic re-login, original identity, pause and costs, stale imports, retries, bulk skips and explicit classifications passed';
END;
$$;
ROLLBACK;
