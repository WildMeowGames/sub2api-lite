-- Local SQL only. Synthetic delivery details never contact an upstream service.
BEGIN;
DO $$
DECLARE
 oid bigint; uid bigint; fresh bigint; aid bigint; jid bigint; request uuid; k record;
BEGIN
 ASSERT (SELECT pause_on_degraded AND auto_relogin_enabled FROM account_automation_config WHERE id=1);
 oid:=lite_record_purchase(gen_random_uuid(),jsonb_build_object(
   'shop','Automation Demo','product','account','currency','CNY','source_id','automation-test',
   'title','Test','quantity',2,'amount',100,'platform','manual',
   'fingerprints',jsonb_build_array(repeat('a',64),repeat('b',64)),'sealed',jsonb_build_array('first','second')));
 SELECT id INTO uid FROM lite_units WHERE order_id=oid AND ordinal=1;
 SELECT id INTO fresh FROM lite_units WHERE order_id=oid AND ordinal=2;
 INSERT INTO accounts(name,platform,type,credentials) VALUES('Automation Demo','openai','oauth',
   '{"email":"automation@example.invalid","chatgpt_account_id":"demo","access_token":"demo-token"}') RETURNING id INTO aid;
 UPDATE lite_units SET account_id=aid,used_at=now(),label='automation@example.invalid' WHERE id=uid;
 UPDATE accounts SET status='error',error_message='HTTP 401 · 上游认证失败，请重新查询额度或重新授权' WHERE id=aid;
 SELECT id INTO STRICT jid FROM lite_authorizations WHERE account_id=aid AND status='renew' AND automatic;
 UPDATE account_automation_config SET auto_relogin_enabled=false WHERE id=1;
 UPDATE lite_authorizations SET status='login',phase='login_queued' WHERE id=jid;
 ASSERT NOT EXISTS(SELECT FROM lite_claim_login());
 ASSERT (SELECT status='login' AND automatic FROM lite_authorizations WHERE id=jid);
 UPDATE account_automation_config SET auto_relogin_enabled=true WHERE id=1;
 SELECT * INTO STRICT k FROM lite_claim_login();
 ASSERT k.job_id=jid AND k.account_id=aid;
 ASSERT lite_fail_login(jid,k.attempt,'network',k.trace,k.version,30);
 UPDATE account_automation_config SET auto_relogin_enabled=false WHERE id=1;
 UPDATE lite_authorizations SET retry_at=now()-interval '1 second' WHERE id=jid;
 ASSERT NOT EXISTS(SELECT FROM lite_claim_login());
 -- A deliberate batch action can take over a queued automatic retry.
 request:=gen_random_uuid();
 ASSERT lite_queue_inventory_login(request,jsonb_build_object('unit_ids',jsonb_build_array(uid)))=1;
 ASSERT (SELECT NOT automatic AND batch_id=request FROM lite_authorizations WHERE id=jid);
 SELECT * INTO STRICT k FROM lite_claim_login();
 ASSERT k.job_id=jid AND k.account_id=aid;
 ASSERT lite_fail_login(jid,k.attempt,'email_verification_required',k.trace,k.version,0);
 ASSERT EXISTS(SELECT FROM lite_current_access WHERE account_id=aid AND category='verification');
 ASSERT lite_queue_inventory_login(gen_random_uuid(),jsonb_build_object('unit_ids',jsonb_build_array(uid,fresh)))=1;
 SELECT * INTO STRICT k FROM lite_claim_login();
 ASSERT k.source_id=fresh AND k.account_id=0;
 ASSERT (SELECT NOT automatic FROM lite_authorizations WHERE id=k.job_id);
 RAISE NOTICE 'Automatic pause defaults, recovery toggle, queued retries, manual login and verification classification passed';
END $$;
ROLLBACK;
