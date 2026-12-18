CREATE TABLE lite_authorizations (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    unit_id bigint REFERENCES lite_units,
    account_id bigint,
    proposed_name text NOT NULL DEFAULT '',
    status text NOT NULL CHECK(status IN ('waiting','paused','done','skipped','failed','renew','checking','verify')),
    reason text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
    lease_until timestamptz, attempts int NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX lite_live_unit ON lite_authorizations(unit_id) WHERE status NOT IN ('done','skipped');
CREATE UNIQUE INDEX lite_live_reauth ON lite_authorizations(account_id) WHERE unit_id IS NULL AND status NOT IN ('done','skipped');
CREATE INDEX lite_auth_due ON lite_authorizations(status,lease_until);
CREATE TABLE lite_removed (
    account_id bigint PRIMARY KEY, name text NOT NULL, email text NOT NULL,
    removed_at timestamptz NOT NULL, upstream_at timestamptz
);

-- Keep identifying fields for the local owner. No password or token is copied.
CREATE FUNCTION lite_retire_account() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL AND OLD.platform='openai' THEN
    IF OLD.parent_account_id IS NULL THEN
       INSERT INTO lite_removed(account_id,name,email,removed_at) VALUES(OLD.id,OLD.name,
        coalesce(OLD.credentials->>'email',OLD.extra->>'email_address',OLD.extra->>'email',''),NEW.deleted_at)
        ON CONFLICT(account_id) DO NOTHING;
       UPDATE lite_authorizations SET status='skipped',reason='removed',updated_at=now()
        WHERE account_id=NEW.id AND status NOT IN ('done','skipped');
    END IF;
    NEW.credentials:='{}'; NEW.extra:='{}'; NEW.schedulable:=false;
 END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER lite_retire BEFORE UPDATE OF deleted_at ON accounts FOR EACH ROW EXECUTE FUNCTION lite_retire_account();

CREATE FUNCTION lite_request_authorization() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.platform='openai' AND NEW.type='oauth' AND NEW.deleted_at IS NULL AND NEW.parent_account_id IS NULL THEN
    IF NEW.status='error' AND NEW.error_message LIKE 'HTTP 401%' AND
      (OLD.status IS DISTINCT FROM NEW.status OR OLD.error_message IS DISTINCT FROM NEW.error_message) THEN
       INSERT INTO lite_authorizations(account_id,status,reason)
         VALUES(NEW.id,'renew','401') ON CONFLICT DO NOTHING;
    ELSIF NEW.status='active' AND OLD.status='error' THEN
       UPDATE lite_authorizations SET status='done',reason='verified',updated_at=now()
         WHERE account_id=NEW.id AND unit_id IS NULL AND status NOT IN ('done','skipped','checking');
    ELSIF NEW.credentials->>'access_token' IS DISTINCT FROM OLD.credentials->>'access_token' THEN
       UPDATE lite_authorizations SET status='verify',reason='verify',updated_at=now(),lease_until=NULL
         WHERE account_id=NEW.id AND unit_id IS NULL AND status IN ('waiting','failed','renew');
    END IF;
 END IF;
 RETURN NULL;
END;
$$;
CREATE TRIGGER lite_request_auth AFTER UPDATE OF status,error_message,credentials ON accounts
 FOR EACH ROW EXECUTE FUNCTION lite_request_authorization();

CREATE FUNCTION lite_inventory(action text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 uid bigint:=(p->>'unit_id')::bigint;
 aid bigint:=(p->>'account_id')::bigint;
 jid bigint:=(p->>'job_id')::bigint;
 q int:=(p->>'quantity')::int;
 o lite_orders;
 u lite_units;
 a accounts;
 j lite_authorizations;
 n int;
 mail text;
BEGIN
 IF action='reserve' THEN
    SELECT * INTO o FROM lite_orders WHERE id=(p->>'order_id')::bigint AND product='account' FOR UPDATE;
    IF NOT FOUND OR q IS NULL OR q NOT BETWEEN 1 AND o.quantity THEN RAISE EXCEPTION '请选择账号批次和数量'; END IF;
    WITH chosen AS (
       SELECT id FROM lite_units WHERE order_id=o.id AND used_at IS NULL AND void_at IS NULL AND delivered_at IS NOT NULL
        AND reserved_at IS NULL AND (expires_at IS NULL OR expires_at>now()) AND (uid IS NULL OR id=uid)
       ORDER BY expires_at NULLS LAST,ordinal LIMIT q FOR UPDATE SKIP LOCKED
    ), allocated AS (
       UPDATE lite_units SET reserved_at=now() WHERE id IN (SELECT id FROM chosen) RETURNING id,ordinal
    )
    INSERT INTO lite_authorizations(unit_id,proposed_name,status)
      SELECT id,concat(coalesce(nullif(btrim(p->>'prefix'),''),o.shop),'-',o.id,'-',ordinal),'waiting' FROM allocated;
    GET DIAGNOSTICS n=ROW_COUNT;
    IF n<>q THEN RAISE EXCEPTION '可用库存不足，请刷新后重试'; END IF;
    RETURN o.id;
 END IF;
 IF action='upstream_removed' THEN
    UPDATE lite_removed SET upstream_at=now() WHERE account_id=aid AND upstream_at IS NULL;
    IF NOT FOUND THEN RAISE EXCEPTION '只可为已移除账号补录一次上游删除确认'; END IF;
    INSERT INTO lite_account_events(account_id,kind,source,after_value) VALUES(aid,'account','local','upstream_removed');
    RETURN aid;
 END IF;
 IF jid IS NOT NULL THEN
    SELECT * INTO j FROM lite_authorizations WHERE id=jid AND status NOT IN ('done','skipped','checking') FOR UPDATE;
    IF NOT FOUND THEN RAISE EXCEPTION '任务已处理或正在运行'; END IF;
    uid:=j.unit_id;
    IF action IN ('pause','skip','resume','retry') THEN
       IF action='retry' AND j.status<>'failed' OR action='resume' AND j.status<>'paused' THEN RAISE EXCEPTION '任务状态已变化'; END IF;
       UPDATE lite_authorizations SET status=CASE WHEN action='skip' THEN 'skipped' WHEN action='pause' THEN 'paused'
           WHEN unit_id IS NULL THEN 'renew' ELSE 'waiting' END,updated_at=now(),reason='',lease_until=NULL WHERE id=jid;
       IF action='skip' THEN UPDATE lite_units SET reserved_at=NULL WHERE id=uid AND used_at IS NULL; END IF;
       RETURN jid;
    END IF;
    IF j.status<>'waiting' THEN RAISE EXCEPTION '请先继续此任务'; END IF;
 END IF;
 SELECT * INTO a FROM accounts WHERE id=aid AND deleted_at IS NULL AND parent_account_id IS NULL AND platform='openai' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION '请选择当前账号池中的账号'; END IF;
 SELECT * INTO u FROM lite_units WHERE id=uid AND used_at IS NULL AND void_at IS NULL AND delivered_at IS NOT NULL
    AND (expires_at IS NULL OR expires_at>now()) AND ((reserved_at IS NULL AND jid IS NULL) OR (reserved_at IS NOT NULL AND jid IS NOT NULL)) FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION '库存已占用、未交付或已过期'; END IF;
 SELECT * INTO STRICT o FROM lite_orders WHERE id=u.order_id;
 IF action='bind' AND o.product='account' THEN
    mail:=lower(coalesce(nullif(a.credentials->>'email',''),a.extra->>'email_address',a.extra->>'email',''));
    IF position('@' IN u.label)>0 AND lower(btrim(u.label))<>mail THEN RAISE EXCEPTION '库存邮箱与授权身份不一致，未绑定'; END IF;
    IF EXISTS(SELECT FROM lite_stock WHERE account_id=aid AND product='account' AND void_at IS NULL) THEN
       RAISE EXCEPTION '此账号已有采购来源，请先核对原绑定'; END IF;
    IF jid IS NOT NULL AND (a.status<>'active' OR a.type<>'oauth' OR coalesce(a.credentials->>'chatgpt_account_id','')='') THEN
       RAISE EXCEPTION '请先完成本人授权并确认账号身份'; END IF;
    IF jid IS NOT NULL THEN
       UPDATE lite_authorizations SET status='done',account_id=aid,updated_at=now() WHERE id=jid;
    END IF;
 ELSIF action<>'consume' OR o.product<>'phone' THEN RAISE EXCEPTION '库存类型不匹配';
 END IF;
 UPDATE lite_units SET used_at=now(),reserved_at=NULL,account_id=aid,
    expires_at=least(expires_at,now()+make_interval(hours=>validity_hours)) WHERE id=uid;
 INSERT INTO lite_account_events(account_id,kind,source,after_value,detail)
    VALUES(aid,'purchase','local',action,jsonb_build_object('order_id',o.id,'unit_id',uid));
 RETURN uid;
END;
$$;
