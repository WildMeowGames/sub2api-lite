ALTER TABLE lite_authorizations DROP CONSTRAINT lite_authorizations_status_check,
 ADD CONSTRAINT lite_authorizations_status_check
 CHECK(status IN ('waiting','login','paused','done','skipped','failed','renew','checking','verify')),
 ADD COLUMN phase text NOT NULL DEFAULT '';

CREATE FUNCTION lite_inventory_login_material(request uuid,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 item jsonb;
 uid bigint;
 n bigint:=0;
 fp bytea:=sha256(convert_to((SELECT jsonb_agg(v->>'fingerprint' ORDER BY v->>'email') FROM jsonb_array_elements(p->'items') v)::text,'UTF8'));
 old lite_operations;
BEGIN
 PERFORM set_config('lite.trace_id',request::text,true);
 INSERT INTO lite_operations(request_id,action,fingerprint) VALUES(request,'login_material',fp) ON CONFLICT DO NOTHING;
 IF NOT FOUND THEN
   SELECT * INTO STRICT old FROM lite_operations WHERE request_id=request;
   IF old.action<>'login_material' OR old.fingerprint<>fp THEN RAISE EXCEPTION '请求编号已被其他操作使用'; END IF;
   RETURN old.result;
 END IF;
 FOR item IN SELECT value FROM jsonb_array_elements(p->'items') LOOP
   SELECT id INTO STRICT uid FROM lite_stock WHERE product='account' AND state IN ('ready','reserved')
     AND lower(btrim(label))=lower(item->>'email');
   IF EXISTS(SELECT FROM lite_authorizations WHERE unit_id=uid AND status IN ('checking','login')) THEN
     RAISE EXCEPTION '账号正在登录，请完成后再修改资料';
   END IF;
   INSERT INTO lite_delivery_items(unit_id,fingerprint,sealed)
     VALUES(uid,item->>'fingerprint',item->>'sealed')
     ON CONFLICT(unit_id) DO UPDATE SET fingerprint=excluded.fingerprint,sealed=excluded.sealed;
   n:=n+1;
 END LOOP;
 UPDATE lite_operations SET result=n WHERE request_id=request;
 INSERT INTO lite_activity(scope,step,outcome,info) VALUES('authorization','login_material','ok',jsonb_build_object('count',n));
 RETURN n;
END;
$$;

CREATE FUNCTION lite_queue_inventory_login(request uuid,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 ids bigint[];
 n bigint;
 fp bytea:=sha256(convert_to(p::text,'UTF8'));
 old lite_operations;
BEGIN
 PERFORM set_config('lite.trace_id',request::text,true);
 INSERT INTO lite_operations(request_id,action,fingerprint) VALUES(request,'login',fp) ON CONFLICT DO NOTHING;
 IF NOT FOUND THEN
   SELECT * INTO STRICT old FROM lite_operations WHERE request_id=request;
   IF old.action<>'login' OR old.fingerprint<>fp THEN RAISE EXCEPTION '请求编号已被其他操作使用'; END IF;
   RETURN old.result;
 END IF;
 SELECT array_agg(DISTINCT v::bigint) INTO ids FROM jsonb_array_elements_text(p->'unit_ids') v;
 IF coalesce(cardinality(ids),0)=0 THEN RAISE EXCEPTION '请选择待登录账号'; END IF;
 IF cardinality(ids)<>(SELECT count(*) FROM lite_authorizations j JOIN lite_stock u ON u.id=j.unit_id
   WHERE j.unit_id=ANY(ids) AND j.account_id IS NULL AND u.product='account' AND u.state='reserved'
    AND j.status IN ('waiting','failed','paused','login','checking')) THEN
   RAISE EXCEPTION '库存状态已变化，请刷新后重新选择';
 END IF;
 UPDATE lite_authorizations SET status='login',reason='',phase='',retry_at=NULL,retry_count=0,updated_at=now()
 WHERE unit_id=ANY(ids) AND account_id IS NULL AND status IN ('waiting','failed','paused');
 n:=cardinality(ids);
 UPDATE lite_operations SET result=n WHERE request_id=request;
 INSERT INTO lite_activity(scope,step,outcome,info) VALUES('authorization','login','ok',jsonb_build_object('count',n));
 RETURN n;
END;
$$;

CREATE FUNCTION lite_complete_inventory_login(jid bigint,attempt integer,trace text,creds jsonb)
 RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 j lite_authorizations;
 u lite_units;
 aid bigint;
 mail text:=btrim(creds->>'email');
 upstream text:=creds->>'chatgpt_account_id';
BEGIN
 PERFORM set_config('lite.trace_id',trace,true);
 SELECT * INTO j FROM lite_authorizations WHERE id=jid AND attempts=attempt AND status='checking'
   AND account_id IS NULL AND unit_id IS NOT NULL FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION '登录任务已变化'; END IF;
 SELECT * INTO u FROM lite_units WHERE id=j.unit_id AND used_at IS NULL AND void_at IS NULL
   AND reserved_at IS NOT NULL AND order_id IN(SELECT id FROM lite_orders WHERE product='account') FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION '库存已变化'; END IF;
 IF coalesce(mail,'')='' OR coalesce(upstream,'')='' OR coalesce(creds->>'access_token','')=''
   OR coalesce(creds->>'refresh_token','')='' OR (position('@' IN u.label)>0 AND lower(btrim(u.label))<>lower(mail)) THEN
   RAISE EXCEPTION '登录身份与库存不一致';
 END IF;
 SELECT id INTO aid FROM accounts WHERE deleted_at IS NULL AND platform='openai' AND type='oauth'
   AND parent_account_id IS NULL AND credentials->>'chatgpt_account_id'=upstream FOR UPDATE;
 IF FOUND THEN
   IF EXISTS(SELECT FROM lite_stock WHERE account_id=aid AND product='account' AND void_at IS NULL) THEN
     RAISE EXCEPTION '该账号已关联其他库存';
   END IF;
   UPDATE accounts SET credentials=credentials||creds,status='active',error_message='',updated_at=now() WHERE id=aid;
 ELSE
   INSERT INTO accounts(name,platform,type,credentials,status,schedulable,extra)
   VALUES(coalesce(nullif(j.proposed_name,''),mail),'openai','oauth',creds,'active',false,
     '{"training_allowed":true,"privacy_mode":"pending"}'::jsonb) RETURNING id INTO aid;
 END IF;
 INSERT INTO account_groups(account_id,group_id)
   SELECT aid,id FROM groups WHERE platform='openai' AND deleted_at IS NULL ORDER BY id LIMIT 1
   ON CONFLICT DO NOTHING;
 UPDATE lite_units SET account_id=aid,used_at=now(),reserved_at=NULL WHERE id=u.id;
 UPDATE lite_authorizations SET account_id=aid,status='done',reason='verified',phase='login_complete',
   updated_at=now(),lease_until=NULL WHERE id=j.id;
 INSERT INTO lite_account_events(account_id,kind,source,after_value,detail)
   VALUES(aid,'purchase','system','bind',jsonb_build_object('order_id',u.order_id,'unit_id',u.id,'job_id',j.id));
 INSERT INTO scheduler_outbox(event_type,account_id) VALUES('account_changed',aid);
 RETURN aid;
END;
$$;
