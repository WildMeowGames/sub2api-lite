-- Use the same durable queue for first login and re-login of an existing account.
CREATE FUNCTION lite_confirm_upstream_deletion(jid bigint,attempt integer,expected text,trace text,failure text)
 RETURNS boolean LANGUAGE plpgsql AS $$
BEGIN
 IF failure NOT IN ('account_deleted','account_deactivated') OR
   NOT lite_confirm_upstream_deletion(jid,attempt,expected,trace) THEN RETURN false; END IF;
 UPDATE lite_upstream_deletions SET snapshot=snapshot||jsonb_build_object('reason',failure)
   WHERE account_id=(SELECT account_id FROM lite_authorizations WHERE id=jid);
 UPDATE lite_authorizations SET reason=failure WHERE id=jid;
 RETURN true;
END;
$$;

CREATE FUNCTION lite_schedule_relogin(jid bigint,attempt integer,expected text,trace text)
 RETURNS void LANGUAGE plpgsql AS $$
DECLARE a accounts; j lite_authorizations; uid bigint;
BEGIN
 PERFORM set_config('lite.trace_id',trace,true);
 SELECT * INTO a FROM accounts WHERE id=(SELECT account_id FROM lite_authorizations WHERE id=jid)
   AND deleted_at IS NULL FOR UPDATE;
 SELECT * INTO j FROM lite_authorizations WHERE id=jid AND attempts=attempt AND status='checking'
   AND unit_id IS NULL FOR UPDATE;
 IF NOT FOUND THEN RETURN; END IF;
 IF a.id IS NULL OR EXISTS(SELECT FROM lite_upstream_deletions WHERE account_id=a.id) THEN
   UPDATE lite_authorizations SET status='skipped',reason='removed',lease_until=NULL,retry_at=NULL,updated_at=now() WHERE id=jid;
   RETURN;
 END IF;
 IF a.status<>'error' OR a.error_message NOT LIKE 'HTTP 401%' OR
    encode(sha256(convert_to(coalesce(a.credentials->>'access_token',''),'UTF8')),'hex')<>expected THEN
   UPDATE lite_authorizations SET status='verify',reason='changed',phase='',lease_until=NULL,retry_at=NULL,updated_at=now() WHERE id=jid;
   RETURN;
 END IF;
 SELECT s.id INTO uid FROM lite_stock s JOIN lite_delivery_items d ON d.unit_id=s.id
   WHERE s.account_id=a.id AND s.product='account' AND s.state='used' AND s.void_at IS NULL
     AND nullif(d.sealed,'') IS NOT NULL ORDER BY s.id LIMIT 1;
 UPDATE lite_authorizations SET status=CASE WHEN uid IS NULL THEN 'waiting' ELSE 'login' END,
   reason=CASE WHEN uid IS NULL THEN 'login_credentials_missing' ELSE '' END,
   phase=CASE WHEN uid IS NULL THEN 'login_failed' ELSE 'login_queued' END,
   lease_until=NULL,retry_at=NULL,retry_count=0,updated_at=now() WHERE id=jid;
END;
$$;

CREATE FUNCTION lite_claim_login() RETURNS TABLE(
 job_id bigint,source_id bigint,order_id bigint,account_id bigint,attempt integer,retries integer,
 trace text,email text,proposed_name text,sealed text,version text) LANGUAGE plpgsql AS $$
BEGIN
 -- Sources may have been removed or replaced while a task was queued.
 UPDATE lite_authorizations j SET status=CASE WHEN a.status='active' THEN 'done' ELSE 'skipped' END,
   reason=CASE WHEN a.status='active' THEN 'verified' ELSE 'removed' END,
   updated_at=now(),lease_until=NULL,retry_at=NULL
 FROM accounts a WHERE j.account_id=a.id AND j.unit_id IS NULL
   AND (j.status='login' OR j.status='checking' AND j.phase LIKE 'login_%' AND j.lease_until<now())
   AND (a.deleted_at IS NOT NULL OR a.status='active' OR EXISTS(SELECT FROM lite_upstream_deletions d WHERE d.account_id=a.id));
 UPDATE lite_authorizations j SET status='failed',reason='login_credentials_missing',phase='login_failed',
   updated_at=now(),lease_until=NULL,retry_at=NULL
 WHERE (j.status='login' OR j.status='checking' AND j.phase LIKE 'login_%' AND j.lease_until<now())
   AND NOT EXISTS(SELECT FROM lite_stock s JOIN lite_delivery_items d ON d.unit_id=s.id
      WHERE s.product='account' AND s.void_at IS NULL AND nullif(d.sealed,'') IS NOT NULL
        AND (j.unit_id=s.id AND j.account_id IS NULL AND s.state='reserved'
          OR j.unit_id IS NULL AND j.account_id=s.account_id AND s.state='used'));
 RETURN QUERY
 WITH next AS (
   SELECT j.id,s.id AS uid,s.order_id,s.label,d.sealed,
     gen_random_uuid()::text AS trace,
     CASE WHEN j.account_id IS NULL THEN '' ELSE
       encode(sha256(convert_to(coalesce(a.credentials->>'access_token',''),'UTF8')),'hex') END AS version
   FROM lite_authorizations j
   LEFT JOIN accounts a ON a.id=j.account_id AND a.deleted_at IS NULL
   JOIN LATERAL (
     SELECT u.* FROM lite_stock u WHERE u.product='account' AND u.void_at IS NULL
       AND (j.unit_id=u.id AND j.account_id IS NULL AND u.state='reserved'
         OR j.unit_id IS NULL AND j.account_id=u.account_id AND u.state='used' AND a.id IS NOT NULL)
     ORDER BY u.id LIMIT 1
   ) s ON true JOIN lite_delivery_items d ON d.unit_id=s.id
   WHERE (j.status='login' AND (j.retry_at IS NULL OR j.retry_at<=now())
     OR j.status='checking' AND j.phase LIKE 'login_%' AND j.lease_until<now())
   ORDER BY j.updated_at,j.id LIMIT 1 FOR UPDATE OF j SKIP LOCKED
 ), claimed AS (
   UPDATE lite_authorizations j SET status='checking',attempts=j.attempts+1,phase='login_start',
     updated_at=now(),retry_at=NULL,lease_until=now()+interval '3 minutes'
   FROM next n WHERE n.id=j.id AND set_config('lite.trace_id',n.trace,true) IS NOT NULL
   RETURNING j.id,n.uid,n.order_id,coalesce(j.account_id,0),j.attempts,j.retry_count,
     n.trace,n.label,j.proposed_name,n.sealed,n.version
 ) SELECT * FROM claimed;
END;
$$;

CREATE FUNCTION lite_complete_relogin(jid bigint,attempt integer,trace text,creds jsonb,expected text,uid bigint)
 RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE a accounts; j lite_authorizations; u lite_units;
 mail text:=btrim(creds->>'email'); upstream text:=creds->>'chatgpt_account_id';
BEGIN
 PERFORM set_config('lite.trace_id',trace,true);
 SELECT * INTO a FROM accounts WHERE id=(SELECT account_id FROM lite_authorizations WHERE id=jid)
   AND deleted_at IS NULL AND platform='openai' AND type='oauth' AND parent_account_id IS NULL FOR UPDATE;
 SELECT * INTO j FROM lite_authorizations WHERE id=jid AND attempts=attempt AND status='checking'
   AND unit_id IS NULL FOR UPDATE;
 IF NOT FOUND THEN RETURN 0; END IF;
 IF a.id IS NULL OR EXISTS(SELECT FROM lite_upstream_deletions WHERE account_id=a.id) THEN
   UPDATE lite_authorizations SET status='skipped',reason='removed',lease_until=NULL,retry_at=NULL,updated_at=now() WHERE id=jid;
   RETURN 0;
 END IF;
 IF encode(sha256(convert_to(coalesce(a.credentials->>'access_token',''),'UTF8')),'hex')<>expected THEN
   UPDATE lite_authorizations SET status='verify',reason='changed',phase='',lease_until=NULL,retry_at=NULL,updated_at=now() WHERE id=jid;
   RETURN 0;
 END IF;
 SELECT * INTO u FROM lite_units WHERE id=uid AND account_id=a.id AND used_at IS NOT NULL AND void_at IS NULL
   AND order_id IN(SELECT id FROM lite_orders WHERE product='account') FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION '库存来源已变化'; END IF;
 IF coalesce(mail,'')='' OR coalesce(upstream,'')='' OR coalesce(creds->>'access_token','')=''
   OR coalesce(creds->>'refresh_token','')=''
   OR lower(btrim(u.label))<>lower(mail)
   OR lower(coalesce(nullif(a.credentials->>'email',''),a.extra->>'email_address',a.extra->>'email',mail))<>lower(mail)
   OR nullif(a.credentials->>'chatgpt_account_id','') IS NOT NULL AND a.credentials->>'chatgpt_account_id'<>upstream THEN
   RAISE EXCEPTION '登录身份与原账号不一致';
 END IF;
 -- Finish first so the account trigger cannot requeue this successful login.
 UPDATE lite_authorizations SET status='done',reason='verified',phase='login_complete',
   updated_at=now(),lease_until=NULL,retry_at=NULL,retry_count=0 WHERE id=jid;
 UPDATE accounts SET credentials=credentials||creds,status='active',error_message='',updated_at=now() WHERE id=a.id;
 INSERT INTO lite_account_events(account_id,kind,source,after_value,detail)
   VALUES(a.id,'reauth','system','done',jsonb_build_object('job_id',jid,'unit_id',uid,'order_id',u.order_id));
 INSERT INTO scheduler_outbox(event_type,account_id) VALUES('account_changed',a.id);
 RETURN a.id;
END;
$$;

CREATE FUNCTION lite_fail_login(jid bigint,attempt integer,failure text,trace text,expected text,delay integer)
 RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE a accounts; j lite_authorizations;
BEGIN
 PERFORM set_config('lite.trace_id',trace,true);
 SELECT * INTO a FROM accounts WHERE id=(SELECT account_id FROM lite_authorizations WHERE id=jid)
   AND deleted_at IS NULL FOR UPDATE;
 SELECT * INTO j FROM lite_authorizations WHERE id=jid AND attempts=attempt AND status='checking' FOR UPDATE;
 IF NOT FOUND THEN RETURN false; END IF;
 IF j.account_id IS NOT NULL AND (a.id IS NULL OR
   encode(sha256(convert_to(coalesce(a.credentials->>'access_token',''),'UTF8')),'hex')<>expected) THEN
   UPDATE lite_authorizations SET status=CASE WHEN a.id IS NULL THEN 'skipped' ELSE 'verify' END,
     reason='changed',phase='',lease_until=NULL,retry_at=NULL,updated_at=now() WHERE id=jid;
   RETURN false;
 END IF;
 IF failure IN ('account_deleted','account_deactivated') THEN
   IF j.account_id IS NOT NULL THEN
     PERFORM lite_save_deleted_account(j.account_id,'renew');
     UPDATE lite_upstream_deletions SET snapshot=snapshot||jsonb_build_object('reason',failure) WHERE account_id=j.account_id;
   ELSE
     UPDATE lite_units SET void_at=now(),reserved_at=NULL WHERE id=j.unit_id AND used_at IS NULL;
   END IF;
   UPDATE lite_authorizations SET status='skipped',reason=failure,phase='login_failed',
     lease_until=NULL,retry_at=NULL,updated_at=now() WHERE id=jid;
 ELSE
   UPDATE lite_authorizations SET status=CASE WHEN delay>0 THEN 'login' ELSE 'failed' END,
     reason=failure,phase=CASE WHEN delay>0 THEN 'login_retry' ELSE 'login_failed' END,
     retry_at=CASE WHEN delay>0 THEN now()+make_interval(secs=>delay) END,
     retry_count=retry_count+(delay>0)::int,lease_until=NULL,updated_at=now() WHERE id=jid;
 END IF;
 RETURN true;
END;
$$;

-- Selection can contain logged-in, banned, verification-required or busy rows.
-- Queue only the rows that can make progress and return their actual count.
CREATE OR REPLACE FUNCTION lite_queue_inventory_login(request uuid,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE ids bigint[]; uid bigint; n bigint:=0; j lite_authorizations; u lite_stock; a accounts;
 fp bytea:=sha256(convert_to(p::text,'UTF8')); old lite_operations; material boolean;
BEGIN
 PERFORM set_config('lite.trace_id',request::text,true);
 INSERT INTO lite_operations(request_id,action,fingerprint) VALUES(request,'login',fp) ON CONFLICT DO NOTHING;
 IF NOT FOUND THEN
   SELECT * INTO STRICT old FROM lite_operations WHERE request_id=request;
   IF old.action<>'login' OR old.fingerprint<>fp THEN RAISE EXCEPTION '请求编号已被其他操作使用'; END IF;
   RETURN old.result;
 END IF;
 SELECT array_agg(DISTINCT v::bigint ORDER BY v::bigint) INTO ids FROM jsonb_array_elements_text(p->'unit_ids') v;
 IF coalesce(cardinality(ids),0) NOT BETWEEN 1 AND 10000 THEN RAISE EXCEPTION '请选择待登录账号'; END IF;
 FOREACH uid IN ARRAY ids LOOP
   SELECT * INTO u FROM lite_stock WHERE id=uid AND product='account' AND void_at IS NULL;
   IF NOT FOUND OR u.state NOT IN ('ready','reserved','used') THEN CONTINUE; END IF;
   IF EXISTS(SELECT FROM lite_current_access WHERE (account_id=u.account_id OR unit_id=uid)
      AND category IN ('deleted','verification')) THEN CONTINUE; END IF;
   material:=EXISTS(SELECT FROM lite_delivery_items WHERE unit_id=uid AND nullif(sealed,'') IS NOT NULL);
   IF u.account_id IS NOT NULL THEN
     SELECT * INTO a FROM accounts WHERE id=u.account_id AND deleted_at IS NULL AND platform='openai'
       AND type='oauth' AND parent_account_id IS NULL FOR UPDATE;
     IF NOT FOUND OR a.status<>'error' THEN CONTINUE; END IF;
     SELECT * INTO j FROM lite_authorizations WHERE account_id=a.id AND unit_id IS NULL
       AND status NOT IN ('done','skipped') FOR UPDATE;
     IF FOUND AND j.status IN ('login','checking','renew','verify') THEN CONTINUE; END IF;
     IF j.id IS NULL THEN
       INSERT INTO lite_authorizations(account_id,proposed_name,status,batch_id)
         VALUES(a.id,a.name,'waiting',request) RETURNING * INTO j;
     END IF;
   ELSE
     PERFORM id FROM lite_units WHERE id=uid AND used_at IS NULL AND void_at IS NULL FOR UPDATE;
     IF NOT FOUND THEN CONTINUE; END IF;
     SELECT * INTO j FROM lite_authorizations WHERE unit_id=uid AND status NOT IN ('done','skipped') FOR UPDATE;
     IF FOUND AND j.status IN ('login','checking') THEN CONTINUE; END IF;
     IF j.id IS NULL THEN
       UPDATE lite_units SET reserved_at=now() WHERE id=uid;
       INSERT INTO lite_authorizations(unit_id,proposed_name,status,batch_id)
         VALUES(uid,coalesce(nullif(u.suggested_name,''),concat(u.shop,'-',u.order_id,'-',u.ordinal)),'waiting',request)
         RETURNING * INTO j;
     END IF;
   END IF;
   UPDATE lite_authorizations SET status=CASE WHEN material THEN 'login' ELSE 'failed' END,
     reason=CASE WHEN material THEN '' ELSE 'login_credentials_missing' END,
     phase=CASE WHEN material THEN 'login_queued' ELSE 'login_failed' END,
     retry_at=NULL,retry_count=0,lease_until=NULL,updated_at=now() WHERE id=j.id;
   n:=n+material::int;
 END LOOP;
 UPDATE lite_operations SET result=n WHERE request_id=request;
 INSERT INTO lite_activity(scope,step,outcome,info)
   VALUES('authorization','login','ok',jsonb_build_object('count',n,'selected',cardinality(ids),'skipped',cardinality(ids)-n));
 RETURN n;
END;
$$;

CREATE OR REPLACE FUNCTION lite_inventory_login_material(request uuid,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE item jsonb; uid bigint; aid bigint; n bigint:=0;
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
   SELECT s.id,s.account_id INTO STRICT uid,aid FROM lite_stock s WHERE s.product='account'
     AND s.state IN ('ready','reserved','used') AND s.void_at IS NULL AND lower(btrim(s.label))=lower(item->>'email');
   IF EXISTS(SELECT FROM lite_authorizations WHERE (unit_id=uid OR account_id=aid AND unit_id IS NULL)
     AND status IN ('checking','login')) THEN RAISE EXCEPTION '账号正在登录，请完成后再修改资料'; END IF;
   INSERT INTO lite_delivery_items(unit_id,fingerprint,sealed) VALUES(uid,item->>'fingerprint',item->>'sealed')
     ON CONFLICT(unit_id) DO UPDATE SET fingerprint=excluded.fingerprint,sealed=excluded.sealed;
   n:=n+1;
 END LOOP;
 UPDATE lite_operations SET result=n WHERE request_id=request;
 INSERT INTO lite_activity(scope,step,outcome,info) VALUES('authorization','login_material','ok',jsonb_build_object('count',n));
 RETURN n;
END;
$$;

CREATE OR REPLACE FUNCTION lite_request_authorization() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.platform='openai' AND NEW.type='oauth' AND NEW.deleted_at IS NULL AND NEW.parent_account_id IS NULL THEN
   IF NEW.status='error' AND NEW.error_message LIKE 'HTTP 401%' AND
     (OLD.status IS DISTINCT FROM NEW.status OR OLD.error_message IS DISTINCT FROM NEW.error_message) THEN
     INSERT INTO lite_authorizations(account_id,status,reason) VALUES(NEW.id,'renew','401') ON CONFLICT DO NOTHING;
   ELSIF NEW.status='active' AND OLD.status='error' THEN
     UPDATE lite_authorizations SET status='done',reason='verified',updated_at=now(),lease_until=NULL,retry_at=NULL,retry_count=0
       WHERE account_id=NEW.id AND unit_id IS NULL AND status NOT IN ('done','skipped')
         AND (status<>'checking' OR phase LIKE 'login_%');
   ELSIF NEW.credentials->>'access_token' IS DISTINCT FROM OLD.credentials->>'access_token' THEN
     UPDATE lite_authorizations SET status='verify',reason='changed',phase='',updated_at=now(),lease_until=NULL,retry_count=0,retry_at=NULL
       WHERE account_id=NEW.id AND unit_id IS NULL AND
         (status IN ('waiting','failed','renew','login') OR status='checking' AND phase LIKE 'login_%');
   END IF;
 END IF;
 RETURN NULL;
END;
$$;

-- Resume the existing waiting 401 tasks through their current purchase source.
UPDATE lite_authorizations j SET status='login',reason='',phase='login_queued',retry_at=NULL,retry_count=0,updated_at=now()
 FROM accounts a WHERE a.id=j.account_id AND j.unit_id IS NULL AND j.status='waiting'
   AND j.reason='authorization' AND a.deleted_at IS NULL AND a.status='error' AND a.error_message LIKE 'HTTP 401%'
   AND NOT EXISTS(SELECT FROM lite_current_access c WHERE c.account_id=a.id)
   AND EXISTS(SELECT FROM lite_stock s JOIN lite_delivery_items d ON d.unit_id=s.id
     WHERE s.account_id=a.id AND s.product='account' AND s.state='used' AND s.void_at IS NULL AND nullif(d.sealed,'') IS NOT NULL);
UPDATE lite_authorizations SET reason='login_credentials_missing',phase='login_failed'
 WHERE unit_id IS NULL AND status='waiting' AND reason='authorization';
