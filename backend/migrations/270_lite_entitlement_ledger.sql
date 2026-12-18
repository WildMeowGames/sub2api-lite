-- These are local inventory records. A reservation never contacts a provider.
CREATE TABLE lite_entitlements (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    job_id bigint NOT NULL REFERENCES lite_authorizations,
    unit_id bigint NOT NULL REFERENCES lite_units,
    state text NOT NULL CHECK(state IN ('reserved','uncertain','used','released')),
    reserved_at timestamptz NOT NULL DEFAULT now(), uncertain_at timestamptz, resolved_at timestamptz
);
CREATE UNIQUE INDEX lite_entitlement_unit ON lite_entitlements(unit_id) WHERE state<>'released';
CREATE UNIQUE INDEX lite_entitlement_job ON lite_entitlements(job_id) WHERE state IN ('reserved','uncertain');
CREATE INDEX lite_entitlement_history ON lite_entitlements(job_id,id);

CREATE FUNCTION lite_entitlement(op text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 j lite_authorizations;
 u lite_units;
 e lite_entitlements;
 aid bigint;
BEGIN
 SELECT * INTO j FROM lite_authorizations WHERE id=(p->>'job_id')::bigint FOR UPDATE;
 IF NOT FOUND OR j.unit_id IS NULL THEN RAISE EXCEPTION '请选择库存授权任务'; END IF;
 IF op='hold_phone' THEN
   IF j.status<>'waiting' OR NOT EXISTS(SELECT FROM lite_stock WHERE id=j.unit_id AND state='reserved') THEN
     RAISE EXCEPTION '任务未等待授权或原库存不可用'; END IF;
   IF EXISTS(SELECT FROM lite_entitlements WHERE job_id=j.id AND state IN ('reserved','uncertain')) THEN
     RAISE EXCEPTION '此任务已有预留或待核对的权益'; END IF;
   SELECT t.* INTO u FROM lite_units t JOIN lite_orders o ON t.order_id=o.id
    WHERE o.product='phone' AND t.delivered_at IS NOT NULL AND t.reserved_at IS NULL
      AND t.void_at IS NULL AND t.used_at IS NULL AND (t.expires_at IS NULL OR t.expires_at>now())
      AND (p->>'unit_id' IS NULL OR t.id=(p->>'unit_id')::bigint)
    ORDER BY t.expires_at NULLS LAST,t.delivered_at,t.id LIMIT 1 FOR UPDATE OF t SKIP LOCKED;
   IF NOT FOUND THEN RAISE EXCEPTION '没有可用的接码权益，未追加采购'; END IF;
   UPDATE lite_units SET reserved_at=now() WHERE id=u.id;
   INSERT INTO lite_entitlements(job_id,unit_id,state) VALUES(j.id,u.id,'reserved') RETURNING id INTO e.id;
   RETURN e.id;
 END IF;
 SELECT * INTO e FROM lite_entitlements WHERE id=(p->>'hold_id')::bigint AND job_id=j.id
   AND state IN ('reserved','uncertain') FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION '这份权益已经处理，请刷新记录'; END IF;
 SELECT * INTO STRICT u FROM lite_units WHERE id=e.unit_id FOR UPDATE;
 IF op='uncertain_phone' AND e.state='reserved' THEN
   UPDATE lite_entitlements SET state='uncertain',uncertain_at=now() WHERE id=e.id;
 ELSIF op='release_phone' THEN
   UPDATE lite_entitlements SET state='released',resolved_at=now() WHERE id=e.id;
   UPDATE lite_units SET reserved_at=NULL WHERE id=u.id AND used_at IS NULL;
 ELSIF op='spent_phone' THEN
   IF u.used_at IS NOT NULL OR (e.state='reserved' AND (u.void_at IS NOT NULL OR u.expires_at<=now())) THEN
     RAISE EXCEPTION '权益已失效或已使用，请核对原记录'; END IF;
   SELECT account_id INTO aid FROM lite_units WHERE id=j.unit_id;
   UPDATE lite_units SET used_at=now(),reserved_at=NULL,account_id=aid,
     expires_at=least(expires_at,now()+make_interval(hours=>validity_hours)) WHERE id=u.id;
   UPDATE lite_entitlements SET state='used',resolved_at=now() WHERE id=e.id;
   IF aid IS NOT NULL THEN
     INSERT INTO lite_account_events(account_id,kind,source,after_value,detail)
       VALUES(aid,'purchase','local','consume',jsonb_build_object('order_id',u.order_id,'unit_id',u.id,'job_id',j.id));
   END IF;
 ELSE RAISE EXCEPTION '请核对权益处理状态';
 END IF;
 RETURN e.id;
END;
$$;

CREATE FUNCTION lite_finish_entitlements() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.status IN ('skipped','failed','done') AND OLD.status IS DISTINCT FROM NEW.status THEN
   -- Only unused reservations are released. Unknown charges await reconciliation.
   WITH released AS (
     UPDATE lite_entitlements SET state='released',resolved_at=now() WHERE job_id=NEW.id AND state='reserved'
       RETURNING unit_id
   )
   UPDATE lite_units SET reserved_at=NULL WHERE id IN (SELECT unit_id FROM released) AND used_at IS NULL;
   IF NEW.status='done' AND NEW.account_id IS NOT NULL THEN
     WITH attached AS (
       UPDATE lite_units SET account_id=NEW.account_id WHERE account_id IS NULL AND used_at IS NOT NULL
        AND id IN (SELECT unit_id FROM lite_entitlements WHERE job_id=NEW.id AND state='used') RETURNING id,order_id
     )
     INSERT INTO lite_account_events(account_id,kind,source,after_value,detail)
       SELECT NEW.account_id,'purchase','local','consume',jsonb_build_object('order_id',order_id,'unit_id',id,'job_id',NEW.id)
       FROM attached;
   END IF;
 END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER lite_close_job_entitlements AFTER UPDATE OF status ON lite_authorizations
 FOR EACH ROW WHEN (NEW.unit_id IS NOT NULL) EXECUTE FUNCTION lite_finish_entitlements();

CREATE FUNCTION lite_end_expired_holds() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.void_at IS NOT NULL OR NEW.expires_at<=now() THEN
   UPDATE lite_entitlements SET state='released',resolved_at=now() WHERE unit_id=NEW.id AND state='reserved';
 END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER lite_expired_holds AFTER UPDATE OF reserved_at,void_at ON lite_units
 FOR EACH ROW WHEN (OLD.reserved_at IS NOT NULL AND NEW.reserved_at IS NULL AND NEW.used_at IS NULL)
 EXECUTE FUNCTION lite_end_expired_holds();

CREATE OR REPLACE FUNCTION lite_command(request uuid,op text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 result_id bigint;
 fp bytea:=sha256(convert_to(p::text,'UTF8'));
BEGIN
 INSERT INTO lite_operations(request_id,action,fingerprint) VALUES(request,op,fp) ON CONFLICT DO NOTHING;
 IF NOT FOUND THEN
    SELECT result INTO result_id FROM lite_operations WHERE request_id=request AND action=op AND fingerprint=fp;
    IF NOT FOUND THEN RAISE EXCEPTION '请求内容变化，请刷新后重试'; END IF;
    RETURN result_id;
 END IF;
 IF op='receipt' THEN
    result_id:=lite_receipt(p);
 ELSIF op='pay' THEN
    result_id:=lite_confirm_payment(p);
 ELSIF op IN ('order','cancel','deliver','replace','refund','allocate') THEN
    IF op='cancel' THEN
       PERFORM 1 FROM lite_orders WHERE id=(p->>'order_id')::bigint FOR UPDATE;
       IF (SELECT payment_state FROM lite_receipts WHERE order_id=(p->>'order_id')::bigint ORDER BY id DESC LIMIT 1)='paid' THEN
          RAISE EXCEPTION '回执显示已付款，请先核对原单'; END IF;
    END IF;
    result_id:=lite_buy(op,p);
 ELSIF op IN ('hold_phone','uncertain_phone','release_phone','spent_phone') THEN
    result_id:=lite_entitlement(op,p);
 ELSIF op IN ('bind','consume','reserve','pause','resume','skip','retry','upstream_removed') THEN
    result_id:=lite_inventory(op,p);
 ELSIF op IN ('correct','rebind') THEN
    result_id:=lite_correct(op,p);
 ELSIF op IN ('voucher','claim','settle') THEN
    result_id:=lite_expense(op,p);
 ELSE RAISE EXCEPTION '未知操作';
 END IF;
 UPDATE lite_operations SET result=result_id WHERE request_id=request;
 RETURN result_id;
END;
$$;

CREATE FUNCTION lite_book_details() RETURNS jsonb LANGUAGE sql STABLE AS $$
 SELECT lite_books()||jsonb_build_object(
  'week',coalesce((SELECT jsonb_object_agg(unit_id,verdict) FROM lite_week_snapshots),'{}'),
  'receipts',coalesce((SELECT jsonb_agg(r ORDER BY id DESC) FROM lite_receipts r),'[]'),
  'checkout_changes',coalesce((SELECT jsonb_object_agg(order_id,c) FROM lite_checkout_changes c),'{}'),
  'holds',coalesce((SELECT jsonb_agg(e ORDER BY id DESC) FROM lite_entitlements e),'[]')
 )
$$;
