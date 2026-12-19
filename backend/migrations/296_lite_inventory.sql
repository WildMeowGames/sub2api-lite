-- Free units are ordinary purchases. Keep the original order and its cost intact.
ALTER TABLE lite_cash DROP CONSTRAINT lite_cash_amount_check,
  ADD CONSTRAINT lite_cash_amount_check CHECK (amount BETWEEN 0 AND 999999999999);

DROP VIEW lite_priced_stock, lite_stock;

CREATE OR REPLACE VIEW lite_order_summary AS
 SELECT o.*,m.external_id,m.platform,coalesce(u.delivered,0) AS delivered,coalesce(u.used,0) AS used,
   c.id AS payment_id,c.amount AS paid,
   CASE WHEN o.cancelled_at IS NOT NULL THEN 'cancelled' WHEN c.id IS NULL THEN 'pending'
        WHEN u.delivered>=o.quantity THEN 'delivered'
        WHEN u.order_id IS NULL THEN 'recorded'
        WHEN u.delivered>0 THEN 'partial' ELSE 'paid' END AS status
 FROM lite_order_records o JOIN lite_merchants m ON m.id=o.merchant_id
 LEFT JOIN lite_cash c ON c.order_id=o.id
 LEFT JOIN (SELECT order_id,count(delivered_at) AS delivered,
    count(used_at) AS used FROM lite_units GROUP BY order_id) u ON u.order_id=o.id;

ALTER TABLE lite_units DROP COLUMN replacement_for;

CREATE OR REPLACE VIEW lite_stock AS
 SELECT u.id,u.order_id,u.ordinal,u.label,u.delivered_at,u.expires_at,u.validity_hours,
  u.reserved_at,u.used_at,u.void_at,u.account_id,o.product,o.shop,o.merchant_id,o.currency,o.paid_at,o.merchant_order,
  CASE WHEN o.product='phone' AND u.used_at IS NOT NULL THEN 'used'
       WHEN u.void_at IS NOT NULL THEN 'void' WHEN u.used_at IS NOT NULL THEN 'used'
       WHEN u.delivered_at IS NULL THEN 'pending' WHEN u.expires_at<=now() THEN 'expired'
       WHEN u.reserved_at IS NOT NULL THEN 'reserved' ELSE 'ready' END AS state,
  o.paid/o.quantity+
    -- Original delivery numbers can have gaps when some items were given away.
    CASE WHEN row_number() OVER (PARTITION BY u.order_id ORDER BY u.ordinal)
        <=mod(o.paid,o.quantity) THEN 1 ELSE 0 END AS cost,
  u.suggested_name,u.phone_verified
 FROM lite_units u JOIN lite_order_summary o ON o.id=u.order_id JOIN lite_orders active ON active.id=o.id;

CREATE VIEW lite_priced_stock AS
 WITH recipients AS (
   SELECT v.unit_id,v.phone_order,p.paid,p.currency,
      count(*) OVER(PARTITION BY v.phone_order) AS n,
      row_number() OVER(PARTITION BY v.phone_order ORDER BY u.order_id,u.ordinal) AS pos
   FROM lite_verification_costs v JOIN lite_units u ON u.id=v.unit_id
   JOIN lite_order_summary p ON p.id=v.phone_order JOIN lite_orders visible ON visible.id=p.id
   WHERE p.product='phone' AND p.paid IS NOT NULL AND NOT EXISTS(SELECT FROM lite_units WHERE order_id=p.id)
 ), charges AS (
   SELECT unit_id AS target,phone_order,paid/n+(pos<=mod(paid,n))::int AS amount,currency FROM recipients
   UNION ALL
   SELECT a.target_unit,s.order_id,s.cost,s.currency FROM lite_phone_attribution a JOIN lite_stock s ON s.id=a.unit_id
    WHERE a.target_unit IS NOT NULL AND s.used_at IS NOT NULL AND s.product='phone'
 ), totals AS (
   SELECT target,currency,sum(amount)::bigint AS service_cost,array_agg(DISTINCT phone_order ORDER BY phone_order) AS phone_orders
     FROM charges GROUP BY target,currency
 )
 SELECT s.*,coalesce(t.service_cost,0) AS phone_cost,s.cost+coalesce(t.service_cost,0) AS total_cost,t.phone_orders
   FROM lite_stock s LEFT JOIN totals t ON t.target=s.id AND t.currency=s.currency AND s.product='account';

CREATE OR REPLACE FUNCTION lite_sources(aid bigint) RETURNS jsonb LANGUAGE sql STABLE AS $$
 SELECT coalesce(jsonb_agg(jsonb_build_object('id',s.id,'shop',s.shop,'product',s.product,'order_id',s.order_id,
   'paid_at',s.paid_at,'delivered_at',s.delivered_at,'used_at',s.used_at,'merchant_order',s.merchant_order,
   'currency',s.currency,'cost',s.cost,'phone_cost',s.phone_cost,'total_cost',s.total_cost,
   'phone_orders',s.phone_orders) ORDER BY s.used_at DESC),'[]')
 FROM lite_priced_stock s WHERE s.account_id=aid AND (s.product='account' OR NOT EXISTS(
   SELECT FROM lite_phone_attribution p WHERE p.unit_id=s.id AND p.target_unit IS NOT NULL))
$$;

CREATE OR REPLACE FUNCTION lite_buy(action text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 oid bigint:=(p->>'order_id')::bigint;
 mid bigint;
 o lite_orders;
 num integer:=(p->>'quantity')::integer;
 at_time timestamptz:=coalesce((p->>'at')::timestamptz,now());
 shop_name text:=btrim(p->>'shop');
 used_count int;
BEGIN
 IF action='order' THEN
    INSERT INTO lite_merchants(platform,external_id,name)
      VALUES(p->>'platform',p->>'source_id',shop_name)
      ON CONFLICT(platform,external_id) DO UPDATE SET name=excluded.name RETURNING id INTO mid;
    INSERT INTO lite_orders(merchant_id,shop,product,title,url,currency,quantity,unit_price,method)
      VALUES(mid,shop_name,p->>'product',p->>'title',coalesce(p->>'url',''),p->>'currency',num,
         (p->>'unit_price')::bigint,p->>'method') RETURNING id INTO oid;
    RETURN oid;
 END IF;
 SELECT * INTO o FROM lite_orders WHERE id=oid FOR UPDATE;
 IF NOT FOUND OR o.cancelled_at IS NOT NULL THEN RAISE EXCEPTION '订单不存在或已取消'; END IF;
 IF o.paid_at IS NULL THEN RAISE EXCEPTION '请先核对实付'; END IF;
 IF action='deliver' THEN
    IF (p ? 'expected_delivered' AND (SELECT delivered FROM lite_order_summary WHERE id=oid)
        IS DISTINCT FROM (p->>'expected_delivered')::int) OR
       (p ? 'expected_receipt' AND (SELECT id FROM lite_receipts WHERE order_id=oid ORDER BY id DESC LIMIT 1)
        IS DISTINCT FROM (p->>'expected_receipt')::bigint) THEN
      RAISE EXCEPTION '交付记录已更新，请刷新后核对本次新增数量';
    END IF;
    IF num IS NULL OR num<1 OR num>o.quantity OR at_time<o.paid_at THEN RAISE EXCEPTION '请核对交付时间和数量'; END IF;
    IF jsonb_array_length(p->'labels') NOT IN (0,num) THEN RAISE EXCEPTION '每行一个库存标识，行数应与交付数量一致'; END IF;
    WITH items AS (
       SELECT id,row_number() OVER(ORDER BY ordinal)::int - 1 AS n FROM lite_units
       WHERE order_id=oid AND delivered_at IS NULL AND void_at IS NULL ORDER BY ordinal LIMIT num
    )
    UPDATE lite_units u SET delivered_at=at_time,label=coalesce(btrim(p->'labels'->>i.n),'')
    FROM items i WHERE i.id=u.id;
    GET DIAGNOSTICS used_count=ROW_COUNT;
    IF used_count<>num THEN RAISE EXCEPTION '交付数量超出剩余数量，请刷新订单'; END IF;
 ELSE RAISE EXCEPTION '操作与当前订单状态不符，请刷新后重试';
 END IF;
 RETURN oid;
END;
$$;

CREATE OR REPLACE FUNCTION lite_record_purchase(req uuid, p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 oid bigint;
 cid bigint;
 qty integer := (p->>'quantity')::int;
 paid bigint := (p->>'amount')::bigint;
 items integer := jsonb_array_length(p->'sealed');
 -- Only stable metadata and ordered fingerprints participate in replay checks.
 fp bytea := sha256(convert_to((p-'sealed')::text,'UTF8'));
BEGIN
 PERFORM set_config('lite.trace_id',req::text,true);
 INSERT INTO lite_operations(request_id,action,fingerprint) VALUES(req,'record_purchase',fp)
 ON CONFLICT DO NOTHING;
 IF NOT FOUND THEN
   SELECT result INTO oid FROM lite_operations WHERE request_id=req AND action='record_purchase' AND fingerprint=fp;
   IF oid IS NULL THEN RAISE EXCEPTION '这次登记已提交，内容有变化，请先查看我的采购'; END IF;
   IF NOT EXISTS(SELECT FROM lite_orders WHERE id=oid) THEN RAISE EXCEPTION '这笔采购已删除，请重新登记'; END IF;
   INSERT INTO lite_activity(scope,step,outcome,order_id) VALUES('purchase','record_purchase','replay',oid);
   RETURN oid;
 END IF;
 IF qty IS NULL OR qty NOT BETWEEN 1 AND 10000 OR paid IS NULL OR paid NOT BETWEEN 0 AND 999999999999
    OR p->>'product' NOT IN ('account','phone')
    OR items IS DISTINCT FROM qty OR jsonb_array_length(p->'fingerprints') IS DISTINCT FROM items THEN
   RAISE EXCEPTION '请核对实付金额和交付份数';
 END IF;
 oid:=lite_buy('order',p||'{"method":"other"}'::jsonb);
 UPDATE lite_orders SET paid_at=created_at WHERE id=oid;
 INSERT INTO lite_cash(order_id,method,amount,occurred_at,manual_entry)
 VALUES(oid,'other',paid,now(),true)
 RETURNING id INTO cid;
 INSERT INTO lite_units(order_id,ordinal,delivered_at) SELECT oid,n,now() FROM generate_series(1,qty) n;
 INSERT INTO lite_delivery_items(unit_id,fingerprint,sealed)
 SELECT id,p->'fingerprints'->>(ordinal-1),p->'sealed'->>(ordinal-1) FROM lite_units WHERE order_id=oid;
 INSERT INTO lite_activity(scope,step,outcome,order_id,info) VALUES('inventory','deliver','ok',oid,
    jsonb_build_object('quantity',qty,'delivered',qty,'lines',items));
 UPDATE lite_operations SET result=oid WHERE request_id=req;
 INSERT INTO lite_activity(scope,step,outcome,order_id,info) VALUES('purchase','record_purchase','ok',oid,
   jsonb_build_object('cash_id',cid,'quantity',qty,'amount',paid,'currency',p->>'currency',
   'duration_ms',round(extract(epoch FROM clock_timestamp()-statement_timestamp())*1000)));
 RETURN oid;
END;
$$;

CREATE OR REPLACE FUNCTION lite_apply_command(request uuid,op text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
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
 IF op='reserve' AND p ? 'unit_ids' THEN
    result_id:=lite_reserve_selected(p);
 ELSIF op='deliver' THEN
    result_id:=lite_buy(op,p);
 ELSIF op IN ('hold_phone','uncertain_phone','release_phone','spent_phone','review_phone') THEN
    result_id:=lite_entitlement(op,p);
 ELSIF op IN ('bind','consume','reserve','pause','resume','skip','retry') THEN
    result_id:=lite_inventory(op,p);
 ELSIF op IN ('correct','rebind') THEN
    result_id:=lite_correct(op,p);
 ELSE RAISE EXCEPTION '未知操作';
 END IF;
 UPDATE lite_operations SET result=result_id WHERE request_id=request;
 RETURN result_id;
END;
$$;

CREATE OR REPLACE FUNCTION lite_correct_assigned(op text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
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
    SELECT * INTO c FROM lite_cash WHERE id=cid AND amount=(p->>'previous')::bigint FOR UPDATE;
    IF NOT FOUND THEN RAISE EXCEPTION '原金额已变化，请刷新后重试'; END IF;
    IF amount_new IS NULL OR amount_new NOT BETWEEN 0 AND 999999999999 OR amount_new=c.amount THEN
       RAISE EXCEPTION '请输入不同于原金额的有效实付金额'; END IF;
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

-- Only a new account uses the default scheduling setting.
CREATE OR REPLACE FUNCTION lite_complete_inventory_login(jid bigint,attempt integer,trace text,creds jsonb)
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
   INSERT INTO accounts(name,platform,type,credentials,status,extra)
   VALUES(coalesce(nullif(j.proposed_name,''),mail),'openai','oauth',creds,'active',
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

-- Use the first recorded response, even when stock was linked by hand later.
-- No backfill or changes to the account's status or scheduling.
CREATE VIEW lite_current_access AS
 WITH latest AS (
   SELECT DISTINCT ON (coalesce(j.account_id,-j.unit_id)) j.*
     FROM lite_authorizations j
     WHERE j.account_id IS NOT NULL OR j.unit_id IS NOT NULL
     ORDER BY coalesce(j.account_id,-j.unit_id),j.updated_at DESC,j.id DESC
 ), issues AS (
   SELECT j.*,coalesce((SELECT min(e.occurred_at) FROM lite_activity e
      WHERE e.job_id=j.id AND e.step='login_failed' AND e.reason=j.reason),j.updated_at) AS confirmed_at,
     CASE WHEN j.reason IN ('account_deleted','account_deactivated') THEN 'deleted' ELSE 'verification' END AS category
   FROM latest j
   WHERE (j.status<>'done' OR j.phase='inventory_imported')
     AND (j.reason IN ('account_deleted','account_deactivated') OR
       (j.status<>'skipped' AND j.reason IN ('email_verification_required','phone_verification_required')))
     AND NOT EXISTS (SELECT FROM lite_upstream_deletions d WHERE d.account_id=j.account_id)
 )
 SELECT j.id AS job_id,j.account_id,j.unit_id,j.proposed_name,j.category,
   jsonb_strip_nulls(jsonb_build_object('confirmed_at',j.confirmed_at,'reason',j.reason,
     'source',CASE WHEN j.unit_id IS NULL THEN 'renew' ELSE 'login' END,
     'five_used',r.five_used,'five_at',r.five_at,'five_reset',r.five_reset,
     'seven_used',r.seven_used,'seven_at',r.seven_at,'seven_reset',r.seven_reset)) AS snapshot
 FROM issues j
 LEFT JOIN LATERAL (
   WITH readings AS MATERIALIZED (
     SELECT observed_at,five_used,seven_used,five_reset,seven_reset FROM lite_quota_samples
       WHERE account_id=j.account_id AND observed_at<=j.confirmed_at
     UNION ALL
     SELECT lite_observed_time(extra->>'codex_usage_updated_at'),
       lite_used_percent(extra->>'codex_5h_used_percent'),lite_used_percent(extra->>'codex_7d_used_percent'),
       lite_observed_time(extra->>'codex_5h_reset_at'),lite_observed_time(extra->>'codex_7d_reset_at')
       FROM accounts WHERE id=j.account_id AND lite_observed_time(extra->>'codex_usage_updated_at')<=j.confirmed_at
   )
   SELECT f.five_used,f.observed_at AS five_at,f.five_reset,s.seven_used,s.observed_at AS seven_at,s.seven_reset
     FROM (SELECT * FROM readings WHERE five_used BETWEEN 0 AND 100 ORDER BY observed_at DESC LIMIT 1) f
     FULL JOIN (SELECT * FROM readings WHERE seven_used BETWEEN 0 AND 100 ORDER BY observed_at DESC LIMIT 1) s ON true
 ) r ON true
 UNION ALL
 SELECT NULL::bigint,d.account_id,NULL::bigint,NULL::text,'deleted',d.snapshot FROM lite_upstream_deletions d;
