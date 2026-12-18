-- Corrections are explicit, version-checked and never edit a settled claim.
CREATE TABLE lite_amount_changes (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, cash_id bigint NOT NULL REFERENCES lite_cash,
    prior_amount bigint NOT NULL, new_amount bigint NOT NULL, recorded_at timestamptz NOT NULL DEFAULT now()
);
CREATE FUNCTION lite_correct(op text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 uid bigint:=(p->>'unit_id')::bigint;
 aid bigint:=(p->>'account_id')::bigint;
 cid bigint:=(p->>'cash_id')::bigint;
 amount_new bigint:=(p->>'amount')::bigint;
 u lite_units;
 c lite_cash;
 o lite_orders;
 email text;
BEGIN
 IF op='correct' THEN
    SELECT * INTO o FROM lite_orders WHERE id=(SELECT order_id FROM lite_cash WHERE id=cid) FOR UPDATE;
    SELECT * INTO c FROM lite_cash WHERE id=cid AND claim_id IS NULL AND amount=(p->>'previous')::bigint FOR UPDATE;
    IF NOT FOUND OR c.refund_of IS NOT NULL OR EXISTS(SELECT FROM lite_cash WHERE refund_of=cid) OR
       amount_new IS NULL OR amount_new=c.amount OR amount_new<(SELECT sum(amount) FROM lite_allocations WHERE payment_id=cid) THEN
       RAISE EXCEPTION '仅能更正未列单、没有退款且足以覆盖已分摊费用的原付款'; END IF;
    INSERT INTO lite_amount_changes(cash_id,prior_amount,new_amount) VALUES(cid,c.amount,amount_new);
    UPDATE lite_cash SET amount=amount_new WHERE id=cid;
    RETURN cid;
 END IF;
 SELECT lower(coalesce(nullif(credentials->>'email',''),extra->>'email_address',extra->>'email','')) INTO email
   FROM accounts WHERE id=aid AND deleted_at IS NULL AND parent_account_id IS NULL AND platform='openai' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION '请选择有效账号'; END IF;
 SELECT * INTO u FROM lite_units WHERE id=uid AND account_id=(p->>'previous')::bigint AND account_id<>aid AND void_at IS NULL FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION '原归属已发生变化或目标账号相同'; END IF;
 SELECT * INTO STRICT o FROM lite_orders WHERE id=u.order_id;
 IF o.product='account' AND (EXISTS(SELECT FROM lite_stock WHERE account_id=aid AND product='account' AND void_at IS NULL)
   OR position('@' IN u.label)>0 AND lower(btrim(u.label))<>email) THEN RAISE EXCEPTION '目标已有来源或与库存身份不符'; END IF;
 UPDATE lite_units SET account_id=aid WHERE id=uid;
 DELETE FROM lite_week_snapshots WHERE unit_id=uid;
 INSERT INTO lite_account_events(account_id,kind,source,after_value,detail)
 SELECT id,'purchase','local',value,jsonb_build_object('order_id',o.id,'unit_id',uid,'previous_account',u.account_id,'new_account',aid)
 FROM (VALUES(u.account_id,'unbind'),(aid,'rebind')) t(id,value);
 RETURN uid;
END;
$$;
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
 IF op IN ('order','pay','cancel','deliver','replace','refund','allocate') THEN
    result_id:=lite_buy(op,p);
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

CREATE FUNCTION lite_release_inactive_jobs() RETURNS integer LANGUAGE plpgsql AS $$
DECLARE n int;
BEGIN
 WITH released AS (
   UPDATE lite_units SET reserved_at=NULL WHERE used_at IS NULL AND (void_at IS NOT NULL OR expires_at<=now())
     AND (reserved_at IS NOT NULL OR EXISTS(SELECT FROM lite_authorizations j WHERE j.unit_id=lite_units.id AND j.status NOT IN ('done','skipped')))
   RETURNING id
 )
 UPDATE lite_authorizations SET status='skipped',reason='expired',updated_at=now() WHERE status NOT IN ('done','skipped') AND unit_id IN (SELECT id FROM released);
 GET DIAGNOSTICS n=ROW_COUNT;
 RETURN n;
END;
$$;
