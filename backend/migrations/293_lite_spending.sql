-- A payment belongs to a purchase. Keep amounts, corrections and shared
-- costs intact while retiring the separate reimbursement workflow.
DROP FUNCTION lite_book_before_cashier();
DROP FUNCTION lite_book_with_sources();
DROP FUNCTION lite_book_records();
DROP FUNCTION lite_books();
DROP FUNCTION lite_expense(text,jsonb);
DROP TRIGGER lite_cash_activity ON lite_cash;
DROP TABLE lite_vouchers, lite_cash_audit;
ALTER TABLE lite_cash
 DROP COLUMN payer, DROP COLUMN payee, DROP COLUMN operator_name,
 DROP COLUMN project, DROP COLUMN voucher, DROP COLUMN claim_id;
DROP TABLE lite_claims;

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
 IF qty IS NULL OR qty NOT BETWEEN 1 AND 10000 OR paid IS NULL OR paid NOT BETWEEN 1 AND 999999999999
    OR p->>'product' NOT IN ('account','phone','fee')
    OR items IS DISTINCT FROM (CASE WHEN p->>'product'='fee' THEN 0 ELSE qty END)
    OR jsonb_array_length(p->'fingerprints') IS DISTINCT FROM items
    OR (p->>'product'='fee' AND qty<>1) THEN
   RAISE EXCEPTION '请核对实付金额和交付份数';
 END IF;
 oid:=lite_buy('order',p||'{"method":"other"}'::jsonb);
 UPDATE lite_orders SET paid_at=created_at WHERE id=oid;
 INSERT INTO lite_cash(order_id,method,amount,occurred_at,manual_entry)
 VALUES(oid,'other',paid,now(),true)
 RETURNING id INTO cid;
 IF p->>'product'<>'fee' THEN
   INSERT INTO lite_units(order_id,ordinal,delivered_at) SELECT oid,n,now() FROM generate_series(1,qty) n;
   INSERT INTO lite_delivery_items(unit_id,fingerprint,sealed)
   SELECT id,p->'fingerprints'->>(ordinal-1),p->'sealed'->>(ordinal-1) FROM lite_units WHERE order_id=oid;
   INSERT INTO lite_activity(scope,step,outcome,order_id,info) VALUES('inventory','deliver','ok',oid,
      jsonb_build_object('quantity',qty,'delivered',qty,'lines',items));
 END IF;
 UPDATE lite_operations SET result=oid WHERE request_id=req;
 INSERT INTO lite_activity(scope,step,outcome,order_id,info) VALUES('purchase','record_purchase','ok',oid,
   jsonb_build_object('cash_id',cid,'quantity',qty,'amount',paid,'currency',p->>'currency',
   'duration_ms',round(extract(epoch FROM clock_timestamp()-statement_timestamp())*1000)));
 RETURN oid;
END;
$$;

CREATE OR REPLACE FUNCTION lite_book_details() RETURNS jsonb LANGUAGE sql STABLE AS $$
 WITH active AS MATERIALIZED (SELECT * FROM lite_orders),
 units AS MATERIALIZED (SELECT u.id FROM lite_units u JOIN active o ON o.id=u.order_id),
 tasks AS MATERIALIZED (
   SELECT j.* FROM lite_authorizations j WHERE j.unit_id IS NULL OR j.unit_id IN (SELECT id FROM units)
 ), holds AS MATERIALIZED (
   SELECT e.* FROM lite_entitlements e JOIN units u ON u.id=e.unit_id JOIN tasks j ON j.id=e.job_id
 ), live_sets AS (
   SELECT s.order_id,min(s.order_id) OVER w AS first_order,count(*) OVER w AS members
   FROM lite_purchase_sets s JOIN active a ON a.id=s.order_id WINDOW w AS (PARTITION BY s.first_order)
 )
 SELECT jsonb_build_object(
  'orders',coalesce((SELECT jsonb_agg(o ORDER BY o.id DESC) FROM lite_order_summary o JOIN active a ON a.id=o.id),'[]'),
  'deleted_orders',coalesce((SELECT jsonb_agg(to_jsonb(o)||to_jsonb(t) ORDER BY t.deleted_at DESC)
    FROM lite_order_summary o JOIN lite_purchase_trash t ON t.order_id=o.id),'[]'),
  'stock',coalesce((SELECT jsonb_agg(s ORDER BY id DESC) FROM lite_stock s),'[]'),
  'cash',coalesce((SELECT jsonb_agg(t ORDER BY occurred_at DESC,id DESC) FROM (
    SELECT c.id,c.order_id,c.amount,c.method,c.occurred_at,c.transaction_no,c.payment_fee,
      o.shop,o.merchant_order,o.product,o.currency,o.merchant_id
    FROM lite_cash c JOIN active o ON c.order_id=o.id
  ) t),'[]'),
  'jobs',coalesce((SELECT jsonb_agg(j ORDER BY j.id DESC) FROM tasks j),'[]'),
  'allocations',coalesce((SELECT jsonb_agg(f) FROM lite_allocations f
    JOIN lite_cash c ON c.id=f.payment_id JOIN active a ON a.id=c.order_id JOIN active b ON b.id=f.target_order),'[]'),
  'accounts',coalesce((SELECT jsonb_agg(t ORDER BY id) FROM (
     SELECT a.*,EXISTS(SELECT FROM lite_account_events e WHERE e.account_id=a.id AND kind='check' AND after_value='degraded') AS ever_degraded
     FROM lite_account_names a
  ) t),'[]'),
  'purchase_sets',coalesce((SELECT jsonb_object_agg(order_id,first_order) FROM live_sets WHERE members>1),'{}'),
  'delivery_units',coalesce((SELECT jsonb_object_agg(d.unit_id,true) FROM lite_delivery_items d JOIN units u ON u.id=d.unit_id),'{}'),
  'week_details',coalesce((SELECT jsonb_object_agg(w.unit_id,jsonb_strip_nulls(jsonb_build_object(
     'as_of',w.as_of,'event_id',w.event_id,'observed_at',e.observed_at,'kind',e.kind,'result',e.after_value)))
     FROM lite_week_snapshots w JOIN units u ON u.id=w.unit_id LEFT JOIN lite_account_events e ON e.id=w.event_id),'{}'),
  'week',coalesce((SELECT jsonb_object_agg(w.unit_id,w.verdict) FROM lite_week_snapshots w JOIN units u ON u.id=w.unit_id),'{}'),
  'receipts',coalesce((SELECT jsonb_agg(r ORDER BY r.id DESC) FROM lite_receipts r JOIN active o ON o.id=r.order_id),'[]'),
  'phone_reviews',coalesce((SELECT jsonb_agg(pr ORDER BY pr.id DESC) FROM lite_phone_reviews pr JOIN holds h ON h.id=pr.hold_id),'[]'),
  'holds',coalesce((SELECT jsonb_agg(h ORDER BY h.id DESC) FROM holds h),'[]'),
  'source_history',coalesce((SELECT jsonb_object_agg(unit_id,jsonb_strip_nulls(to_jsonb(s)-'unit_id')) FROM lite_source_history s),'{}'),
  'phone_attribution',coalesce((SELECT jsonb_object_agg(unit_id,to_jsonb(p)-'unit_id') FROM lite_phone_attribution p),'{}')
 )
$$;

CREATE OR REPLACE FUNCTION lite_activity_transition() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_TABLE_NAME='lite_authorizations' THEN
    IF TG_OP='UPDATE' AND (OLD.status,OLD.attempts,OLD.reason) IS NOT DISTINCT FROM
        (NEW.status,NEW.attempts,NEW.reason) THEN RETURN NULL; END IF;
    INSERT INTO lite_activity(scope,step,outcome,reason,account_id,order_id,job_id,info)
      VALUES('authorization','job_state',
        CASE WHEN NEW.status='failed' THEN 'failed' WHEN NEW.status='waiting' THEN 'attention'
             WHEN NEW.status='checking' THEN 'started' ELSE 'ok' END,NEW.reason,NEW.account_id,
        (SELECT order_id FROM lite_units WHERE id=NEW.unit_id),NEW.id,
        jsonb_strip_nulls(jsonb_build_object('unit_id',NEW.unit_id,'before',OLD.status,
           'after',NEW.status,'attempt',NEW.attempts,
           'duration_ms',CASE WHEN OLD.status='checking' THEN greatest(0,round(extract(epoch FROM NEW.updated_at-OLD.updated_at)*1000)) END)));
 ELSIF TG_TABLE_NAME='lite_entitlements' THEN
    INSERT INTO lite_activity(scope,step,outcome,order_id,job_id,info)
      VALUES('inventory','hold_state',CASE WHEN NEW.state='uncertain' THEN 'attention' ELSE 'ok' END,
        (SELECT order_id FROM lite_units WHERE id=NEW.unit_id),NEW.job_id,
        jsonb_strip_nulls(jsonb_build_object('unit_id',NEW.unit_id,'hold_id',NEW.id,'before',OLD.state,'after',NEW.state)));
 ELSIF TG_TABLE_NAME='lite_receipts' THEN
    INSERT INTO lite_activity(scope,step,outcome,order_id,info)
      VALUES('purchase','receipt_state','ok',NEW.order_id,jsonb_strip_nulls(jsonb_build_object(
        'receipt_id',NEW.id,'after',NEW.payment_state,'quantity',NEW.quantity,'delivered',NEW.delivered)));
 ELSIF TG_TABLE_NAME='lite_cash' THEN
    INSERT INTO lite_activity(scope,step,outcome,order_id,info)
      VALUES('finance',CASE WHEN TG_OP='INSERT' THEN 'payment_posted' ELSE 'amount_changed' END,'ok',NEW.order_id,
         jsonb_strip_nulls(jsonb_build_object('cash_id',NEW.id,'amount',NEW.amount,'previous_amount',OLD.amount)));
 END IF;
 RETURN NULL;
END;
$$;
CREATE TRIGGER lite_cash_activity AFTER INSERT OR UPDATE OF amount ON lite_cash
 FOR EACH ROW EXECUTE FUNCTION lite_activity_transition();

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
 IF op IN ('deliver','replace','allocate') THEN
    result_id:=lite_buy(op,p);
 ELSIF op IN ('hold_phone','uncertain_phone','release_phone','spent_phone','review_phone') THEN
    result_id:=lite_entitlement(op,p);
 ELSIF op IN ('bind','consume','reserve','pause','resume','skip','retry','upstream_removed') THEN
    result_id:=lite_inventory(op,p);
 ELSIF op IN ('correct','rebind') THEN
    result_id:=lite_correct(op,p);
 ELSE RAISE EXCEPTION '未知操作';
 END IF;
 UPDATE lite_operations SET result=result_id WHERE request_id=request;
 RETURN result_id;
END;
$$;

CREATE OR REPLACE FUNCTION lite_command(request uuid,op text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 affected bigint[];
BEGIN
 IF EXISTS(SELECT FROM lite_operations WHERE request_id=request) THEN
   RETURN lite_apply_command(request,op,p);
 END IF;
 SELECT ARRAY(
   SELECT (p->>'order_id')::bigint
   UNION SELECT (p->>'target')::bigint WHERE op='allocate'
   UNION SELECT u.order_id FROM lite_units u WHERE u.id=(p->>'unit_id')::bigint
   UNION SELECT u.order_id FROM lite_authorizations j JOIN lite_units u ON u.id=j.unit_id WHERE j.id=(p->>'job_id')::bigint
   UNION SELECT u.order_id FROM lite_entitlements e JOIN lite_units u ON u.id=e.unit_id WHERE e.id=(p->>'hold_id')::bigint
   UNION SELECT c.order_id FROM lite_cash c WHERE c.id=(p->>'cash_id')::bigint
 ) INTO affected;
 PERFORM id FROM lite_order_records WHERE id=ANY(affected) ORDER BY id FOR UPDATE;
 IF EXISTS(SELECT FROM lite_purchase_trash WHERE order_id=ANY(affected)) THEN
   RAISE EXCEPTION '相关采购已删除，请先恢复后再操作';
 END IF;
 RETURN lite_apply_command(request,op,p);
END;
$$;

CREATE OR REPLACE FUNCTION lite_run_command(request uuid,op text,p jsonb,area text) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 result_id bigint;
 original boolean;
 oid bigint;
BEGIN
 PERFORM set_config('lite.trace_id',request::text,true);
 result_id:=lite_command(request,op,p-'lookup_trace'-'store_estimate'-'store_price');
 original:=NOT EXISTS(SELECT FROM lite_activity WHERE trace_id=request::text AND step=op AND outcome='ok');
 IF op='order' AND original AND (p->>'store_price' IS NOT NULL OR p->'store_estimate'->>'total' IS NOT NULL) THEN
   INSERT INTO lite_order_quotes(order_id,store_price,quantity,method,total,fee,buyer_fee,subtotal,trace_id)
     VALUES(result_id,(p->>'store_price')::bigint,(p->>'quantity')::int,p->>'method',
        (p->'store_estimate'->>'total')::bigint,(p->'store_estimate'->>'fee')::numeric,
        (p->'store_estimate'->>'buyer_fee')::boolean,(p->'store_estimate'->>'subtotal')::bigint,
        (p->>'lookup_trace')::uuid);
 END IF;
 oid:=CASE WHEN op='order' THEN result_id ELSE (p->>'order_id')::bigint END;
 IF oid IS NULL AND p->>'unit_id' IS NOT NULL THEN
   SELECT order_id INTO oid FROM lite_units WHERE id=(p->>'unit_id')::bigint;
 END IF;
 IF oid IS NULL AND p->>'cash_id' IS NOT NULL THEN
   SELECT order_id INTO oid FROM lite_cash WHERE id=(p->>'cash_id')::bigint;
 END IF;
 INSERT INTO lite_activity(scope,step,outcome,account_id,order_id,job_id,info)
 VALUES(area,op,CASE WHEN original THEN 'ok' ELSE 'replay' END,(p->>'account_id')::bigint,oid,(p->>'job_id')::bigint,
    jsonb_strip_nulls(jsonb_build_object('result_id',result_id,
       'lookup_trace',CASE WHEN op='order' AND p->>'lookup_trace' ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
         AND EXISTS(SELECT FROM lite_activity WHERE trace_id=p->>'lookup_trace' AND scope='market') THEN p->>'lookup_trace' END,
       'quantity',(p->>'quantity')::bigint,
       'unit_id',(p->>'unit_id')::bigint,'hold_id',(p->>'hold_id')::bigint,'cash_id',(p->>'cash_id')::bigint,
       'receipt_id',(p->>'receipt_id')::bigint,
       'duration_ms',round(extract(epoch FROM clock_timestamp()-statement_timestamp())*1000))));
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
    IF amount_new IS NULL OR amount_new NOT BETWEEN 1 AND 999999999999 OR amount_new=c.amount THEN
       RAISE EXCEPTION '请输入不同于原金额的有效实付金额'; END IF;
    IF amount_new<(SELECT sum(amount) FROM lite_allocations WHERE payment_id=cid) THEN
       RAISE EXCEPTION '更正后的实付不能低于已分摊费用'; END IF;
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

CREATE OR REPLACE FUNCTION lite_change_purchase(req uuid, op text, p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 oid bigint:=(p->>'order_id')::bigint;
 fp bytea:=sha256(convert_to(p::text,'UTF8'));
 trash_id uuid;
 mid bigint;
 group_id bigint;
 next_first bigint;
 members int;
 payment bigint;
 units bigint[];
 jobs bigint[];
 holds bigint[];
 detached bigint[];
BEGIN
 IF op NOT IN ('delete_purchase','restore_purchase','purge_purchase') OR oid IS NULL OR oid<1 THEN RAISE EXCEPTION '请选择要删除的采购记录'; END IF;
 PERFORM set_config('lite.trace_id',req::text,true);
 INSERT INTO lite_operations(request_id,action,fingerprint) VALUES(req,op,fp)
 ON CONFLICT DO NOTHING;
 IF NOT FOUND THEN
   IF NOT EXISTS(SELECT FROM lite_operations WHERE request_id=req AND action=op AND fingerprint=fp AND result=oid)
     THEN RAISE EXCEPTION '操作编号已使用，请刷新后重试'; END IF;
   RETURN oid;
 END IF;

 SELECT merchant_id INTO mid FROM lite_order_records WHERE id=oid FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION '采购记录已删除，请刷新列表'; END IF;

 SELECT deletion_id INTO trash_id FROM lite_purchase_trash WHERE order_id=oid;
 IF op='delete_purchase' THEN
   IF trash_id IS NOT NULL THEN RAISE EXCEPTION '这笔采购已在已删除列表中'; END IF;
   INSERT INTO lite_purchase_trash(order_id,deletion_id) VALUES(oid,req);
 ELSE
   -- A second click on a stale card cannot purge a restored or re-deleted order.
   IF trash_id IS NULL OR trash_id::text IS DISTINCT FROM p->>'deletion_id' THEN
     RAISE EXCEPTION '删除状态已变化，请刷新已删除列表';
   END IF;
   IF op='restore_purchase' THEN DELETE FROM lite_purchase_trash WHERE order_id=oid; END IF;
 END IF;
 IF op<>'purge_purchase' THEN
   UPDATE lite_operations SET result=oid WHERE request_id=req;
   INSERT INTO lite_activity(scope,step,outcome,order_id) VALUES('purchase',op,'ok',oid);
   RETURN oid;
 END IF;

 -- Keep sibling purchases grouped, including when deleting the first member.
 SELECT first_order INTO group_id FROM lite_purchase_sets WHERE order_id=oid;
 IF group_id IS NOT NULL THEN
   PERFORM id FROM lite_order_records WHERE id=group_id FOR UPDATE;
   DELETE FROM lite_purchase_sets WHERE order_id=oid;
   SELECT min(order_id),count(*) INTO next_first,members FROM lite_purchase_sets WHERE first_order=group_id;
   IF members<2 THEN
     DELETE FROM lite_purchase_sets WHERE first_order=group_id;
   ELSIF group_id=oid THEN
     UPDATE lite_purchase_sets SET first_order=next_first WHERE first_order=group_id;
   END IF;
 END IF;

 SELECT id INTO payment FROM lite_cash WHERE order_id=oid FOR UPDATE;
 DELETE FROM lite_allocations WHERE target_order=oid OR payment_id=payment;
 DELETE FROM lite_amount_changes WHERE cash_id=payment;
 DELETE FROM lite_cash WHERE order_id=oid;

 -- An unused reservation on a different phone order goes back into its stock.
 -- Keep the task solely for reconciling billed or uncertain charges there.
 SELECT ARRAY(SELECT id FROM lite_units WHERE order_id=oid) INTO units;
 SELECT ARRAY(SELECT id FROM lite_authorizations WHERE unit_id=ANY(units) FOR UPDATE) INTO jobs;
 UPDATE lite_authorizations SET status='skipped',updated_at=now(),reason='purchase_deleted'
   WHERE id=ANY(jobs) AND status NOT IN ('done','skipped');
 PERFORM id FROM lite_units WHERE id=ANY(units) FOR UPDATE;
 SELECT ARRAY(SELECT id FROM lite_entitlements WHERE unit_id=ANY(units) FOR UPDATE) INTO holds;
 SELECT ARRAY(SELECT DISTINCT job_id FROM lite_entitlements WHERE id=ANY(holds)) INTO detached;
 DELETE FROM lite_phone_charge_refs WHERE hold_id=ANY(holds);
 DELETE FROM lite_phone_reviews WHERE hold_id=ANY(holds);
 DELETE FROM lite_entitlements WHERE id=ANY(holds);
 -- Drop automatic releases with no service history. Explicit reviews on a
 -- different phone purchase belong to that purchase and must survive.
 DELETE FROM lite_entitlements e WHERE job_id=ANY(jobs) AND state='released'
    AND NOT EXISTS(SELECT FROM lite_phone_reviews r WHERE r.hold_id=e.id);
 DELETE FROM lite_authorizations j WHERE (j.id=ANY(jobs) OR (j.id=ANY(detached) AND j.reason='purchase_deleted' AND j.unit_id IS NULL))
    AND NOT EXISTS(SELECT FROM lite_entitlements WHERE job_id=j.id);
 UPDATE lite_authorizations SET unit_id=NULL,reason='purchase_deleted',updated_at=now() WHERE id=ANY(jobs);
 DELETE FROM lite_week_snapshots WHERE unit_id=ANY(units);
 -- The encrypted values and uniqueness fingerprints cascade from lite_units.
 DELETE FROM lite_units WHERE order_id=oid;

 DELETE FROM lite_delivery_checks WHERE order_id=oid;
 DELETE FROM lite_receipts WHERE order_id=oid;
 DELETE FROM lite_checkout_reviews WHERE checkout_id IN (SELECT id FROM lite_checkout_attempts WHERE order_id=oid);
 DELETE FROM lite_checkout_attempts WHERE order_id=oid;
 DELETE FROM lite_checkout_changes WHERE order_id=oid;
 DELETE FROM lite_order_quotes WHERE order_id=oid;
 DELETE FROM lite_order_records WHERE id=oid;
 DELETE FROM lite_merchants WHERE id=mid AND NOT EXISTS(SELECT FROM lite_order_records WHERE merchant_id=mid);
 UPDATE lite_operations SET result=oid WHERE request_id=req;
 INSERT INTO lite_activity(scope,step,outcome,order_id,info)
 VALUES('purchase',op,'ok',oid,jsonb_build_object('quantity',cardinality(units)));
 RETURN oid;
END;
$$;
