-- Keep background checks and account actions independently configurable.
CREATE TABLE account_automation_config (
    id smallint PRIMARY KEY CHECK (id = 1),
    pause_on_degraded boolean NOT NULL DEFAULT true,
    auto_relogin_enabled boolean NOT NULL DEFAULT true
);
INSERT INTO account_automation_config(id) VALUES (1);

-- Explicit login requests keep running when automatic recovery is disabled.
ALTER TABLE lite_authorizations ADD COLUMN automatic boolean NOT NULL DEFAULT false;
UPDATE lite_authorizations SET automatic=true WHERE unit_id IS NULL AND batch_id IS NULL;

CREATE OR REPLACE FUNCTION lite_claim_login() RETURNS TABLE(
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
   WHERE (NOT j.automatic OR (SELECT auto_relogin_enabled FROM account_automation_config WHERE id=1))
     AND (j.status='login' AND (j.retry_at IS NULL OR j.retry_at<=now())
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
     IF FOUND AND j.status IN ('login','checking','renew','verify') AND (NOT j.automatic OR j.status='checking') THEN CONTINUE; END IF;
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
     retry_at=NULL,retry_count=0,lease_until=NULL,automatic=false,batch_id=request,updated_at=now() WHERE id=j.id;
   n:=n+material::int;
 END LOOP;
 UPDATE lite_operations SET result=n WHERE request_id=request;
 INSERT INTO lite_activity(scope,step,outcome,info)
   VALUES('authorization','login','ok',jsonb_build_object('count',n,'selected',cardinality(ids),'skipped',cardinality(ids)-n));
 RETURN n;
END;
$$;

CREATE OR REPLACE FUNCTION lite_request_authorization() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.platform='openai' AND NEW.type='oauth' AND NEW.deleted_at IS NULL AND NEW.parent_account_id IS NULL THEN
   IF NEW.status='error' AND NEW.error_message LIKE 'HTTP 401%' AND
     (OLD.status IS DISTINCT FROM NEW.status OR OLD.error_message IS DISTINCT FROM NEW.error_message) THEN
     INSERT INTO lite_authorizations(account_id,status,reason,automatic) VALUES(NEW.id,'renew','401',true) ON CONFLICT DO NOTHING;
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
