-- The current workflow records one payment. A historical order may have
-- no stock at all. Such an order must not create a pending delivery.
DROP VIEW lite_stock;
DROP VIEW lite_order_summary;
DROP TRIGGER lite_cancel_after_refund ON lite_order_records;
DROP FUNCTION lite_check_cancellation();
DROP FUNCTION lite_review_delivery(jsonb);
DROP FUNCTION lite_reconcile_order(text,jsonb);
DROP FUNCTION lite_apply_received(bigint,bigint);
DROP FUNCTION lite_confirm_payment(jsonb);
DROP FUNCTION lite_confirm_planned_payment(jsonb);
DROP FUNCTION lite_receipt(jsonb);
DROP FUNCTION lite_buy(text,jsonb);
ALTER FUNCTION lite_buy_order(text,jsonb) RENAME TO lite_buy;
DROP TABLE lite_delivery_adjustments;
DROP TABLE lite_phone_balances;
ALTER TABLE lite_cash
 DROP COLUMN refund_hold_id, DROP COLUMN refund_review_id, DROP COLUMN refund_of,
 ADD CONSTRAINT lite_payment_reference_required CHECK (manual_entry OR transaction_no IS NOT NULL),
 ADD CONSTRAINT lite_payment_fee_bounds CHECK (payment_fee IS NULL OR payment_fee BETWEEN 0 AND amount::numeric/100),
 ADD CONSTRAINT lite_one_payment_per_order UNIQUE(order_id);

CREATE VIEW lite_order_summary AS
 SELECT o.*,m.external_id,m.platform,coalesce(u.delivered,0) AS delivered,coalesce(u.used,0) AS used,
   c.id AS payment_id,c.amount AS paid,
   CASE WHEN o.cancelled_at IS NOT NULL THEN 'cancelled' WHEN c.id IS NULL THEN 'pending'
        WHEN o.product='fee' OR u.delivered>=o.quantity THEN 'delivered'
        WHEN u.order_id IS NULL THEN 'recorded'
        WHEN u.delivered>0 THEN 'partial' ELSE 'paid' END AS status
 FROM lite_order_records o JOIN lite_merchants m ON m.id=o.merchant_id
 LEFT JOIN lite_cash c ON c.order_id=o.id
 LEFT JOIN (SELECT order_id,count(delivered_at) FILTER (WHERE replacement_for IS NULL) AS delivered,
    count(used_at) AS used FROM lite_units GROUP BY order_id) u ON u.order_id=o.id;

CREATE VIEW lite_stock AS
 SELECT u.*,o.product,o.shop,o.merchant_id,o.currency,o.paid_at,o.merchant_order,
  CASE WHEN o.product='phone' AND u.used_at IS NOT NULL THEN 'used'
       WHEN u.void_at IS NOT NULL THEN 'void' WHEN u.used_at IS NOT NULL THEN 'used'
       WHEN u.delivered_at IS NULL THEN 'pending' WHEN u.expires_at<=now() THEN 'expired'
       WHEN u.reserved_at IS NOT NULL THEN 'reserved' ELSE 'ready' END AS state,
  CASE WHEN u.replacement_for IS NOT NULL THEN 0 ELSE o.paid/o.quantity+
    CASE WHEN u.ordinal<=mod(o.paid,o.quantity) THEN 1 ELSE 0 END END AS cost
 FROM lite_units u JOIN lite_order_summary o ON o.id=u.order_id JOIN lite_orders active ON active.id=o.id;

CREATE OR REPLACE FUNCTION lite_buy_single(action text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 oid bigint:=(p->>'order_id')::bigint;
 mid bigint;
 o lite_orders;
 c lite_cash;
 num integer:=(p->>'quantity')::integer;
 money bigint:=(p->>'amount')::bigint;
 at_time timestamptz:=coalesce((p->>'at')::timestamptz,now());
 shop_name text:=btrim(p->>'shop');
 dest bigint:=(p->>'target')::bigint;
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
 SELECT * INTO STRICT c FROM lite_cash WHERE order_id=oid;
 IF action='deliver' AND o.product<>'fee' THEN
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
 ELSIF action='replace' AND o.product='account' THEN
    UPDATE lite_units SET void_at=now() WHERE id=dest AND order_id=oid AND delivered_at IS NOT NULL
       AND void_at IS NULL AND reserved_at IS NULL;
    IF NOT FOUND THEN RAISE EXCEPTION '该库存不能补发'; END IF;
    INSERT INTO lite_units(order_id,ordinal,label,delivered_at,replacement_for)
       SELECT oid,max(ordinal)+1,coalesce(p->>'label',''),now(),dest FROM lite_units WHERE order_id=oid;
 ELSIF action='allocate' AND o.product='fee' THEN
    IF NOT EXISTS(SELECT FROM lite_orders WHERE id=dest AND currency=o.currency AND product='account' AND paid_at IS NOT NULL)
        OR money<0 OR money IS NULL THEN RAISE EXCEPTION '请选择同币种的已付账号订单'; END IF;
    DELETE FROM lite_allocations WHERE payment_id=c.id AND target_order=dest;
    IF money+(SELECT coalesce(sum(amount),0) FROM lite_allocations WHERE payment_id=c.id)>c.amount THEN RAISE EXCEPTION '分摊金额超过实付余额'; END IF;
    IF money>0 THEN INSERT INTO lite_allocations(payment_id,target_order,amount) VALUES(c.id,dest,money); END IF;
 ELSE RAISE EXCEPTION '操作与当前订单状态不符，请刷新后重试';
 END IF;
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
 IF op IN ('deliver','replace','allocate') THEN
    result_id:=lite_buy(op,p);
 ELSIF op IN ('hold_phone','uncertain_phone','release_phone','spent_phone','review_phone') THEN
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
    SELECT * INTO c FROM lite_cash WHERE id=cid AND claim_id IS NULL AND amount=(p->>'previous')::bigint FOR UPDATE;
    IF NOT FOUND OR amount_new IS NULL OR amount_new=c.amount OR amount_new<(SELECT sum(amount) FROM lite_allocations WHERE payment_id=cid) THEN
       RAISE EXCEPTION '仅能更正未列单且足以覆盖已分摊费用的原付款'; END IF;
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
      VALUES('finance',CASE WHEN TG_OP='INSERT' THEN 'payment_posted' WHEN OLD.claim_id IS DISTINCT FROM NEW.claim_id THEN 'claim_line'
         ELSE 'amount_changed' END,'ok',NEW.order_id,
         jsonb_strip_nulls(jsonb_build_object('cash_id',NEW.id,'claim_id',NEW.claim_id,
           'amount',NEW.amount,'previous_amount',OLD.amount)));
 END IF;
 RETURN NULL;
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
 payments bigint[];
 claims bigint[];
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

 PERFORM id FROM lite_cash WHERE order_id=oid FOR UPDATE;
 SELECT array_agg(id),array_agg(DISTINCT claim_id) INTO payments,claims FROM lite_cash WHERE order_id=oid;
 DELETE FROM lite_allocations WHERE target_order=oid OR payment_id=ANY(payments);
 DELETE FROM lite_vouchers WHERE cash_id=ANY(payments);
 DELETE FROM lite_cash_audit WHERE cash_id=ANY(payments);
 DELETE FROM lite_amount_changes WHERE cash_id=ANY(payments);
 DELETE FROM lite_cash WHERE order_id=oid;
 DELETE FROM lite_claims c WHERE id=ANY(claims) AND NOT EXISTS(SELECT FROM lite_cash WHERE claim_id=c.id);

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
