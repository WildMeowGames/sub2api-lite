-- All foreign keys continue to point to the stored record. The updatable
-- view exposes only active orders to purchasing, inventory and analysis.
ALTER TABLE lite_orders RENAME TO lite_order_records;
CREATE TABLE lite_purchase_trash (
 order_id bigint PRIMARY KEY REFERENCES lite_order_records ON DELETE CASCADE,
 deletion_id uuid NOT NULL UNIQUE,
 deleted_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE VIEW lite_orders AS SELECT r.* FROM lite_order_records r
 WHERE NOT EXISTS (SELECT FROM lite_purchase_trash t WHERE t.order_id=r.id);

-- Existing views keep references to the physical table after the rename.
-- The full summary still supplies the amount and quantities in the trash.
CREATE OR REPLACE VIEW lite_stock AS
 SELECT u.*,o.product,o.shop,o.merchant_id,o.currency,o.paid_at,o.merchant_order,
  CASE WHEN o.product='phone' AND u.used_at IS NOT NULL THEN 'used'
       WHEN u.delivered_at IS NULL AND u.ordinal>o.quantity-o.cancelled_delivery THEN 'returned'
       WHEN u.void_at IS NOT NULL THEN 'void' WHEN u.used_at IS NOT NULL THEN 'used'
       WHEN u.delivered_at IS NULL THEN 'pending' WHEN u.expires_at<=now() THEN 'expired'
       WHEN u.reserved_at IS NOT NULL THEN 'reserved' ELSE 'ready' END AS state,
  CASE WHEN u.replacement_for IS NOT NULL OR u.ordinal>o.quantity-o.cancelled_delivery THEN 0
    ELSE coalesce(b.remaining,trunc(o.net/(o.quantity-o.cancelled_delivery))+
      CASE WHEN u.ordinal<=mod(o.net,o.quantity-o.cancelled_delivery) THEN 1 ELSE 0 END)
  END AS cost
 FROM lite_units u JOIN lite_order_summary o ON o.id=u.order_id JOIN lite_orders active ON active.id=o.id
 LEFT JOIN lite_phone_balances b ON b.unit_id=u.id;

CREATE OR REPLACE VIEW lite_source_history AS
 SELECT u.id AS unit_id,
   min(e.observed_at) FILTER (WHERE e.after_value='degraded') AS degraded_at,
   min(e.observed_at) FILTER (WHERE e.after_value='removed') AS removed_at,
   min(e.observed_at) FILTER (WHERE e.after_value='upstream_removed') AS upstream_at
 FROM lite_units u JOIN lite_orders o ON o.id=u.order_id AND o.product='account'
 JOIN lite_account_events e ON e.account_id=u.account_id AND e.observed_at>=u.used_at
   AND (u.void_at IS NULL OR e.observed_at<u.void_at)
   AND ((e.kind='check' AND e.after_value='degraded')
     OR (e.kind='account' AND e.after_value IN ('removed','upstream_removed')))
 GROUP BY u.id;

CREATE OR REPLACE VIEW lite_phone_attribution AS
 SELECT p.id AS unit_id,coalesce(r.occurred_at,p.used_at) AS charged_at,
   CASE WHEN s.currency=o.currency THEN s.id END AS target_unit,
   CASE WHEN p.account_id IS NULL THEN 'no_owner'
        WHEN s.id IS NULL THEN 'no_source'
        WHEN s.currency<>o.currency THEN 'currency'
        WHEN s.id=j.unit_id THEN 'task' ELSE 'time' END AS reason
 FROM lite_units p JOIN lite_orders o ON p.order_id=o.id AND o.product='phone'
 LEFT JOIN lite_entitlements h ON h.unit_id=p.id AND h.state='used'
 LEFT JOIN lite_authorizations j ON j.id=h.job_id AND j.status='done' AND j.account_id=p.account_id
 LEFT JOIN LATERAL (
   SELECT occurred_at FROM lite_phone_reviews WHERE hold_id=h.id AND billing='used' ORDER BY id LIMIT 1
 ) r ON true
 LEFT JOIN LATERAL (
   SELECT u.id,a.currency FROM lite_units u JOIN lite_orders a ON a.id=u.order_id AND a.product='account'
   WHERE u.account_id=p.account_id AND u.used_at IS NOT NULL
     AND (u.id=j.unit_id OR u.used_at<=coalesce(r.occurred_at,p.used_at)
       AND (u.void_at IS NULL OR u.void_at>coalesce(r.occurred_at,p.used_at)))
   ORDER BY (u.id=j.unit_id) DESC NULLS LAST,u.used_at DESC,u.id DESC LIMIT 1
 ) s ON true
 WHERE p.used_at IS NOT NULL;

CREATE OR REPLACE FUNCTION lite_buy_order(action text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 anchor bigint:=(p->>'with_order')::bigint;
 link_to lite_orders;
 oid bigint;
 group_id bigint;
 n integer;
BEGIN
 IF action<>'order' OR anchor IS NULL THEN RETURN lite_buy_single(action,p); END IF;
 SELECT * INTO link_to FROM lite_orders WHERE id=anchor FOR UPDATE;
 IF NOT FOUND OR link_to.cancelled_at IS NOT NULL OR link_to.product='fee' OR p->>'product' NOT IN ('account','phone') THEN
   RAISE EXCEPTION '关联的采购单不存在、已取消或属于共用费用';
 END IF;
 SELECT first_order INTO group_id FROM lite_purchase_sets WHERE order_id=anchor;
 group_id:=coalesce(group_id,anchor);
 PERFORM id FROM lite_order_records WHERE id=group_id FOR UPDATE;
 SELECT count(*) INTO n FROM lite_purchase_sets s JOIN lite_orders a ON a.id=s.order_id WHERE s.first_order=group_id;
 IF greatest(n,1) IS DISTINCT FROM (p->>'expected_members')::integer THEN
   RAISE EXCEPTION '同次采购已有变化，请查看已有订单再添加';
 END IF;
 oid:=lite_buy_single(action,p);
 INSERT INTO lite_purchase_sets(order_id,first_order) VALUES(anchor,group_id) ON CONFLICT DO NOTHING;
 INSERT INTO lite_purchase_sets(order_id,first_order) VALUES(oid,group_id);
 INSERT INTO lite_activity(scope,step,outcome,order_id,info)
 SELECT 'purchase','purchase_link','ok',item,
   jsonb_build_object('first_order',group_id,'related_order',CASE WHEN item=oid THEN anchor ELSE oid END,
     'count',greatest(n,1)+1) FROM unnest(ARRAY[anchor,oid]) item;
 RETURN oid;
END;
$$;

-- A manual entry has one server timestamp and one sealed item per stock unit.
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
 INSERT INTO lite_cash(order_id,method,amount,payer,payee,operator_name,project,occurred_at,manual_entry)
 VALUES(oid,'other',paid,'personal',p->>'shop','本人','',now(),true)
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

-- A charge or an unresolved hold can outlive its original account purchase.
-- Such jobs may finish reconciling the other order, but cannot reserve again.
CREATE OR REPLACE FUNCTION lite_entitlement(op text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 j lite_authorizations;
 h lite_entitlements;
 u lite_units;
 details lite_phone_reviews;
 ref text:=nullif(btrim(p->>'service_ref'),'');
 ref_time timestamptz:=coalesce((p->>'observed_at')::timestamptz,clock_timestamp());
 previous lite_phone_reviews;
 followup boolean:=op='review_phone';
 merchant bigint;
 delivery_new text:=coalesce(p->>'delivery_result','unknown');
 reason_new text:=coalesce(p->>'review_reason','manual_review');
BEGIN
 SELECT * INTO j FROM lite_authorizations WHERE id=(p->>'job_id')::bigint FOR UPDATE;
 IF NOT FOUND OR (j.unit_id IS NULL AND (j.reason<>'purchase_deleted' OR op='hold_phone')) THEN RAISE EXCEPTION '请选择库存授权任务'; END IF;
 IF j.unit_id IS NOT NULL AND NOT EXISTS(SELECT FROM lite_stock WHERE id=j.unit_id) THEN
   RAISE EXCEPTION '请先恢复账号采购';
 END IF;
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
   INSERT INTO lite_entitlements(job_id,unit_id,state) VALUES(j.id,u.id,'reserved') RETURNING id INTO h.id;
   RETURN h.id;
 END IF;

 -- Lock the stock row before the hold, in the same order as expiration and a full refund.
 SELECT t.* INTO u FROM lite_units t JOIN lite_entitlements e ON e.unit_id=t.id
   WHERE e.id=(p->>'hold_id')::bigint AND e.job_id=j.id FOR UPDATE OF t;
 SELECT * INTO h FROM lite_entitlements WHERE id=(p->>'hold_id')::bigint AND job_id=(p->>'job_id')::bigint
    AND (followup AND state='used' OR NOT followup AND state IN ('reserved','uncertain')) FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION '这份权益已经处理，请刷新记录'; END IF;
 IF NOT EXISTS(SELECT FROM lite_orders WHERE id=u.order_id) THEN RAISE EXCEPTION '请先恢复接码采购'; END IF;
 SELECT * INTO previous FROM lite_phone_reviews WHERE hold_id=h.id ORDER BY id DESC LIMIT 1;
 IF (followup OR p ? 'previous_review') AND previous.id IS DISTINCT FROM (p->>'previous_review')::bigint THEN
    RAISE EXCEPTION '扣费核对记录已变化，请先刷新任务';
 END IF;
 IF ref_time>clock_timestamp()+interval '1 minute' OR ref_time < h.reserved_at-interval '1 minute'
    OR (ref_time<previous.occurred_at AND NOT (op='spent_phone' AND previous.billing='uncertain')) THEN RAISE EXCEPTION '请核对结果发生时间和上次记录'; END IF;
 IF ref IS NOT NULL AND ref !~ '^[a-zA-Z0-9_.:/-]{1,128}$' THEN RAISE EXCEPTION '请填写单次服务的流水号'; END IF;
 ref:=coalesce(ref,previous.service_ref);
 -- A bill may predate the network incident which led to the first review.
 -- It confirms the charge, without erasing an already observed delivery.
 IF delivery_new='unknown' AND previous.delivery IS NOT NULL AND NOT followup THEN
   delivery_new:=previous.delivery;
 END IF;
 IF previous.delivery='received' AND delivery_new<>'received' THEN
   RAISE EXCEPTION '已核实的交付不能退回待确认或未收到';
 END IF;
 IF followup THEN
   IF previous.service_ref IS NOT NULL AND previous.service_ref<>ref THEN
     RAISE EXCEPTION '已扣费的服务流水号不能替换，请核对原记录';
   END IF;
   IF previous.delivery IN ('expired','missing') AND delivery_new='unknown' THEN
     RAISE EXCEPTION '已核实的交付不能退回待确认或未收到';
   END IF;
   IF (previous.delivery,previous.reason,previous.service_ref) IS NOT DISTINCT FROM (delivery_new,reason_new,ref) THEN
     RETURN h.id;
   END IF;
 ELSIF op='uncertain_phone' THEN
   IF h.state='reserved' THEN
     UPDATE lite_entitlements SET state='uncertain',uncertain_at=clock_timestamp() WHERE id=h.id RETURNING * INTO h;
   END IF;
 ELSIF op='release_phone' THEN
   UPDATE lite_entitlements SET state='released',resolved_at=clock_timestamp() WHERE id=h.id RETURNING * INTO h;
   UPDATE lite_units SET reserved_at=NULL WHERE id=u.id AND used_at IS NULL;
 ELSIF op='spent_phone' THEN
   IF u.used_at IS NOT NULL OR (h.state='reserved' AND (u.void_at IS NOT NULL OR u.expires_at<=now())) THEN
     RAISE EXCEPTION '权益已失效或已使用，请核对原记录';
   END IF;
   -- A skipped task can have its account stock reserved again by someone else.
   -- Only completion of this specific task establishes an automatic owner.
   UPDATE lite_units SET used_at=ref_time,reserved_at=NULL,
     account_id=CASE WHEN j.status='done' THEN j.account_id END,
     expires_at=least(expires_at,ref_time+make_interval(hours=>validity_hours))
     WHERE id=u.id RETURNING * INTO u;
   UPDATE lite_entitlements SET state='used',resolved_at=clock_timestamp() WHERE id=h.id RETURNING * INTO h;
   IF u.account_id IS NOT NULL THEN
     INSERT INTO lite_account_events(account_id,kind,source,after_value,detail)
       VALUES(u.account_id,'purchase','local','consume',jsonb_build_object('order_id',u.order_id,'unit_id',u.id,'job_id',j.id));
   END IF;
 ELSE RAISE EXCEPTION '请核对权益处理状态';
 END IF;
 SELECT merchant_id INTO STRICT merchant FROM lite_orders WHERE id=u.order_id;
 IF h.state='used' AND ref IS NOT NULL THEN
   INSERT INTO lite_phone_charge_refs(merchant_id,service_ref,hold_id) VALUES(merchant,ref,h.id)
     ON CONFLICT DO NOTHING;
   IF NOT FOUND AND NOT EXISTS(SELECT FROM lite_phone_charge_refs WHERE merchant_id=merchant AND service_ref=ref AND hold_id=h.id) THEN
     RAISE EXCEPTION '此商家的服务流水号已登记扣费，未重复消耗';
   END IF;
 END IF;
 INSERT INTO lite_phone_reviews(hold_id,merchant_id,billing,delivery,reason,service_ref,occurred_at)
    VALUES(h.id,merchant,h.state,delivery_new,reason_new,ref,ref_time) RETURNING * INTO details;
 INSERT INTO lite_activity(scope,step,outcome,reason,account_id,order_id,job_id,info)
 VALUES('inventory','phone_review',
   CASE WHEN h.state='uncertain' OR h.state='used' AND details.delivery<>'received'
    OR h.state='released' AND details.delivery='received' THEN 'attention' ELSE 'ok' END,
   details.reason,u.account_id,u.order_id,h.job_id,
   jsonb_strip_nulls(jsonb_build_object('hold_id',h.id,'unit_id',h.unit_id,'review_id',details.id,
     'previous_review',previous.id,'previous_delivery',previous.delivery,'job_status',j.status,
     'void_at',u.void_at,'expires_at',u.expires_at,
     'source',details.source,'billing',details.billing,'delivery_result',details.delivery,
     'observed_at',details.occurred_at,'elapsed_ms',greatest(0,round(extract(epoch FROM details.occurred_at-h.reserved_at)*1000)))));
 RETURN h.id;
END;
$$;

-- A tab opened before deletion can still hold unit, job or payment IDs.
-- Serialize edits with deletion and keep the original command's replay semantics.
ALTER FUNCTION lite_command(uuid,text,jsonb) RENAME TO lite_apply_command;
CREATE FUNCTION lite_command(request uuid,op text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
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
     OR (op='claim' AND c.id IN (SELECT value::bigint FROM jsonb_array_elements_text(p->'ids')))
     OR (op='settle' AND c.claim_id=(p->>'claim_id')::bigint)
 ) INTO affected;
 PERFORM id FROM lite_order_records WHERE id=ANY(affected) ORDER BY id FOR UPDATE;
 IF EXISTS(SELECT FROM lite_purchase_trash WHERE order_id=ANY(affected)) THEN
   RAISE EXCEPTION '相关采购已删除，请先恢复后再操作';
 END IF;
 RETURN lite_apply_command(request,op,p);
END;
$$;

-- Remove one local entry without refunding a merchant or removing gateway accounts.
CREATE FUNCTION lite_change_purchase(req uuid, op text, p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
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
 DELETE FROM lite_delivery_adjustments WHERE order_id=oid;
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
 DELETE FROM lite_phone_balances WHERE unit_id=ANY(units);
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

-- Every section uses the same live set. A reversible deletion does not
-- rewrite costs, timestamps, inventory IDs, claims, or authorization history.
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
    SELECT c.*,o.shop,o.merchant_order,o.product,o.currency,o.merchant_id,cl.issued_at,cl.settled_at,
      ARRAY(SELECT id FROM lite_vouchers WHERE cash_id=c.id ORDER BY id) AS files
    FROM lite_cash c JOIN active o ON c.order_id=o.id LEFT JOIN lite_claims cl ON cl.id=c.claim_id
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
