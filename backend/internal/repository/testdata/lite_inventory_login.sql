-- Synthetic inventory only. No upstream service is contacted.
BEGIN;
DO $$
DECLARE
 p jsonb:=jsonb_build_object('shop','Demo','product','account','currency','CNY','source_id','login-test',
   'title','Test','quantity',3,'amount',1001,'platform','manual',
   'fingerprints',jsonb_build_array(repeat('a',64),repeat('b',64),repeat('c',64)),
   'sealed',jsonb_build_array('sample-one','sample-two','sample-three'));
 oid bigint; u bigint[]; j bigint; aid bigint; count_before bigint;
 request uuid:=gen_random_uuid(); batch uuid:=gen_random_uuid(); materials jsonb; creds jsonb;
BEGIN
 INSERT INTO groups(name,platform) VALUES('OpenAI','openai') ON CONFLICT DO NOTHING;
 oid:=lite_record_purchase(gen_random_uuid(),p);
 SELECT array_agg(id ORDER BY ordinal) INTO u FROM lite_units WHERE order_id=oid;
 UPDATE lite_units SET label='login-'||ordinal||'@example.invalid',suggested_name='Demo-'||ordinal WHERE order_id=oid;
 materials:=jsonb_build_object('items',jsonb_build_array(jsonb_build_object('email','LOGIN-1@example.invalid',
   'sealed','updated-sample','fingerprint',repeat('d',64))));
 ASSERT lite_inventory_login_material(request,materials)=1;
 ASSERT lite_inventory_login_material(request,materials)=1;
 ASSERT (SELECT sealed='updated-sample' FROM lite_delivery_items WHERE unit_id=u[1]);
 ASSERT lite_run_command(batch,'reserve',jsonb_build_object('unit_ids',to_jsonb(u),'quantity',3),'authorization')=3;
 request:=gen_random_uuid();
 ASSERT lite_queue_inventory_login(request,jsonb_build_object('unit_ids',to_jsonb(u[1:2])))=2;
 ASSERT lite_queue_inventory_login(request,jsonb_build_object('unit_ids',to_jsonb(u[1:2])))=2;
 ASSERT (SELECT count(*)=2 FROM lite_authorizations WHERE unit_id=ANY(u) AND status='login');
 SELECT id INTO STRICT j FROM lite_authorizations WHERE unit_id=u[1];
 BEGIN
   PERFORM lite_inventory_login_material(gen_random_uuid(),materials);
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='changed credentials while logging in';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 PERFORM lite_run_command(gen_random_uuid(),'pause',jsonb_build_object('job_id',j),'authorization');
 ASSERT (SELECT status='paused' FROM lite_authorizations WHERE id=j);
 ASSERT lite_queue_inventory_login(gen_random_uuid(),jsonb_build_object('unit_ids',jsonb_build_array(u[1])))=1;
 UPDATE lite_authorizations SET status='checking',attempts=1,phase='login_password' WHERE id=j;
 creds:=jsonb_build_object('email','login-1@example.invalid','chatgpt_account_id','sample-upstream',
   'access_token','sample-access','refresh_token','sample-refresh','expires_at',extract(epoch FROM now()+interval '1 day')::bigint);
 SELECT count(*) INTO count_before FROM accounts;
 BEGIN
   PERFORM lite_complete_inventory_login(j,1,gen_random_uuid()::text,creds||'{"email":"wrong@example.invalid"}'::jsonb);
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='saved the wrong identity';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 ASSERT (SELECT count(*)=count_before FROM accounts);
 aid:=lite_complete_inventory_login(j,1,gen_random_uuid()::text,creds);
 ASSERT (SELECT name='Demo-1' AND schedulable AND credentials=creds FROM accounts WHERE id=aid);
 ASSERT EXISTS(SELECT FROM account_groups WHERE account_id=aid);
 ASSERT (SELECT account_id=aid AND state='used' AND order_id=oid FROM lite_stock WHERE id=u[1]);
 ASSERT (SELECT account_id=aid AND status='done' AND phase='login_complete' FROM lite_authorizations WHERE id=j);
 ASSERT (lite_book_details()->'jobs') @> jsonb_build_array(jsonb_build_object('id',j,'phase','login_complete'));
 BEGIN
   PERFORM lite_complete_inventory_login(j,1,gen_random_uuid()::text,creds);
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='completed a task twice';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 ASSERT (SELECT count(*)=count_before+1 FROM accounts);
 SELECT id INTO STRICT j FROM lite_authorizations WHERE unit_id=u[2];
 UPDATE lite_authorizations SET status='checking',attempts=1 WHERE id=j;
 BEGIN
   PERFORM lite_complete_inventory_login(j,1,gen_random_uuid()::text,creds||'{"email":"login-2@example.invalid"}'::jsonb);
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='reassigned another inventory source';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 ASSERT (SELECT account_id=aid AND state='used' FROM lite_stock WHERE id=u[1]);
 -- An existing account with scheduling paused must stay paused.
 creds:=creds||'{"email":"login-2@example.invalid","chatgpt_account_id":"paused-upstream"}'::jsonb;
 INSERT INTO accounts(name,platform,type,credentials,status,schedulable)
   VALUES('Paused','openai','oauth',creds,'active',false) RETURNING id INTO aid;
 ASSERT lite_complete_inventory_login(j,1,gen_random_uuid()::text,creds)=aid;
 ASSERT (SELECT NOT schedulable FROM accounts WHERE id=aid);
 ASSERT (SELECT paid=1001 FROM lite_order_summary WHERE id=oid);
 RAISE NOTICE 'Login queue, material matching, pause, identity, atomic account binding and cost preservation passed';
END;
$$;
ROLLBACK;
