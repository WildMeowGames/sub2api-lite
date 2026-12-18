-- Purchases stand alone. A stock item keeps its order and optional login
-- hints independently of whether the user has authorized an account yet.
ALTER TABLE lite_authorizations
 ADD COLUMN batch_id uuid,
 ADD COLUMN retry_count integer NOT NULL DEFAULT 0,
 ADD COLUMN retry_at timestamptz;
ALTER TABLE lite_units
 ADD COLUMN suggested_name text,
 ADD COLUMN phone_verified boolean NOT NULL DEFAULT false;
ALTER TABLE lite_order_records DROP CONSTRAINT lite_orders_product_check,
 ADD CONSTRAINT lite_orders_product_check CHECK(product IN ('account','phone'));
DROP FUNCTION lite_buy_single(text,jsonb);


CREATE OR REPLACE VIEW lite_order_summary AS
 SELECT o.*,m.external_id,m.platform,coalesce(u.delivered,0) AS delivered,coalesce(u.used,0) AS used,
   c.id AS payment_id,c.amount AS paid,
   CASE WHEN o.cancelled_at IS NOT NULL THEN 'cancelled' WHEN c.id IS NULL THEN 'pending'
        WHEN u.delivered>=o.quantity THEN 'delivered'
        WHEN u.order_id IS NULL THEN 'recorded'
        WHEN u.delivered>0 THEN 'partial' ELSE 'paid' END AS status
 FROM lite_order_records o JOIN lite_merchants m ON m.id=o.merchant_id
 LEFT JOIN lite_cash c ON c.order_id=o.id
 LEFT JOIN (SELECT order_id,count(delivered_at) FILTER (WHERE replacement_for IS NULL) AS delivered,
    count(used_at) AS used FROM lite_units GROUP BY order_id) u ON u.order_id=o.id;

CREATE OR REPLACE VIEW lite_stock AS
 SELECT u.id,u.order_id,u.ordinal,u.label,u.delivered_at,u.expires_at,u.validity_hours,
  u.reserved_at,u.used_at,u.void_at,u.account_id,u.replacement_for,o.product,o.shop,o.merchant_id,o.currency,o.paid_at,o.merchant_order,
  CASE WHEN o.product='phone' AND u.used_at IS NOT NULL THEN 'used'
       WHEN u.void_at IS NOT NULL THEN 'void' WHEN u.used_at IS NOT NULL THEN 'used'
       WHEN u.delivered_at IS NULL THEN 'pending' WHEN u.expires_at<=now() THEN 'expired'
       WHEN u.reserved_at IS NOT NULL THEN 'reserved' ELSE 'ready' END AS state,
  CASE WHEN u.replacement_for IS NOT NULL THEN 0 ELSE o.paid/o.quantity+
    -- Original delivery numbers can have gaps when some items were given away.
    CASE WHEN row_number() OVER (PARTITION BY u.order_id ORDER BY (u.replacement_for IS NOT NULL),u.ordinal)
        <=mod(o.paid,o.quantity) THEN 1 ELSE 0 END END AS cost,
  u.suggested_name,u.phone_verified
 FROM lite_units u JOIN lite_order_summary o ON o.id=u.order_id JOIN lite_orders active ON active.id=o.id;

CREATE OR REPLACE FUNCTION lite_buy(action text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 oid bigint:=(p->>'order_id')::bigint;
 mid bigint;
 o lite_orders;
 num integer:=(p->>'quantity')::integer;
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
 ELSIF action='replace' AND o.product='account' THEN
    UPDATE lite_units SET void_at=now() WHERE id=dest AND order_id=oid AND delivered_at IS NOT NULL
       AND void_at IS NULL AND reserved_at IS NULL;
    IF NOT FOUND THEN RAISE EXCEPTION '该库存不能补发'; END IF;
    INSERT INTO lite_units(order_id,ordinal,label,delivered_at,replacement_for)
       SELECT oid,max(ordinal)+1,coalesce(p->>'label',''),now(),dest FROM lite_units WHERE order_id=oid;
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
 IF qty IS NULL OR qty NOT BETWEEN 1 AND 10000 OR paid IS NULL OR paid NOT BETWEEN 1 AND 999999999999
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

-- Only the OAuth response handlers call these functions. Command payloads,
-- account notes and editable error strings are never deletion evidence.
CREATE TABLE lite_upstream_deletions (
 account_id bigint PRIMARY KEY,
 confirmed_at timestamptz NOT NULL,
 snapshot jsonb NOT NULL
);

CREATE OR REPLACE VIEW lite_account_names AS
 SELECT a.id,a.name,coalesce(nullif(a.credentials->>'email',''),a.extra->>'email_address',a.extra->>'email','') email,
    a.created_at,a.status,a.schedulable,a.disabled_at,a.disable_reason,NULL::timestamptz AS removed_at,d.confirmed_at AS upstream_at
 FROM accounts a LEFT JOIN lite_upstream_deletions d ON d.account_id=a.id
 WHERE a.platform='openai' AND a.deleted_at IS NULL AND a.parent_account_id IS NULL
 UNION ALL SELECT r.account_id,r.name,r.email,NULL,'removed',false,NULL,NULL,r.removed_at,d.confirmed_at
 FROM lite_removed r LEFT JOIN lite_upstream_deletions d USING(account_id);

-- A stale quota result, a scheduling toggle or a later 401 cannot revive
-- a confirmed deletion. Local removal is still allowed.
CREATE FUNCTION lite_keep_deleted() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.deleted_at IS NULL AND EXISTS(SELECT FROM lite_upstream_deletions WHERE account_id=NEW.id) THEN
    NEW.status:='error';
    NEW.error_message:='上游账号已删除';
    NEW.schedulable:=false;
 END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER lite_keep_deleted BEFORE UPDATE OF status,error_message,schedulable ON accounts
 FOR EACH ROW EXECUTE FUNCTION lite_keep_deleted();

-- Snapshot the last valid reading of each window independently. Never apply
-- live window rollover to these readings, even after local removal.
CREATE FUNCTION lite_save_deleted_account(aid bigint,origin text) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
 at_time timestamptz:=clock_timestamp();
 data jsonb;
BEGIN
 WITH readings AS MATERIALIZED (
   SELECT observed_at,five_used,seven_used,five_reset,seven_reset FROM lite_quota_samples
    WHERE account_id=aid AND observed_at<=at_time
    AND (five_used BETWEEN 0 AND 100 OR seven_used BETWEEN 0 AND 100)
    UNION ALL
    SELECT lite_observed_time(extra->>'codex_usage_updated_at'),
      lite_used_percent(extra->>'codex_5h_used_percent'),lite_used_percent(extra->>'codex_7d_used_percent'),
      lite_observed_time(extra->>'codex_5h_reset_at'),lite_observed_time(extra->>'codex_7d_reset_at')
      FROM accounts WHERE id=aid AND lite_observed_time(extra->>'codex_usage_updated_at')<=at_time
 )
 SELECT jsonb_strip_nulls(jsonb_build_object('confirmed_at',at_time,'source',origin,
    'five_used',f.five_used,'five_at',f.observed_at,'five_reset',f.five_reset,
    'seven_used',s.seven_used,'seven_at',s.observed_at,'seven_reset',s.seven_reset))
 INTO data FROM accounts a
 LEFT JOIN LATERAL (
   SELECT five_used,observed_at,five_reset FROM readings
    WHERE five_used BETWEEN 0 AND 100
    ORDER BY observed_at DESC LIMIT 1
 ) f ON true
 LEFT JOIN LATERAL (
   SELECT seven_used,observed_at,seven_reset FROM readings
    WHERE seven_used BETWEEN 0 AND 100
    ORDER BY observed_at DESC LIMIT 1
 ) s ON true WHERE a.id=aid;
 INSERT INTO lite_upstream_deletions(account_id,confirmed_at,snapshot) VALUES(aid,at_time,data)
 ON CONFLICT DO NOTHING;
 IF NOT FOUND THEN RETURN; END IF;
 UPDATE accounts SET status='error',error_message='上游账号已删除',schedulable=false,updated_at=at_time WHERE id=aid;
 INSERT INTO scheduler_outbox(event_type,account_id) VALUES('account_changed',aid);
 INSERT INTO lite_account_events(account_id,observed_at,kind,source,after_value,detail)
   VALUES(aid,at_time,'account','system','upstream_removed',data);
 UPDATE lite_authorizations SET status='skipped',reason='account_deleted',updated_at=at_time,lease_until=NULL,retry_at=NULL
    WHERE account_id=aid AND unit_id IS NULL AND status NOT IN ('done','skipped');
END;
$$;

CREATE FUNCTION lite_confirm_upstream_deletion(jid bigint, attempt integer, expected text, trace text)
RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE aid bigint;
BEGIN
 PERFORM set_config('lite.trace_id',trace,true);
 SELECT a.id INTO aid FROM accounts a JOIN lite_authorizations j ON j.account_id=a.id AND j.id=jid
   WHERE a.platform='openai' AND a.type='oauth' AND a.deleted_at IS NULL AND a.parent_account_id IS NULL
     AND a.status='error' AND a.error_message LIKE 'HTTP 401%' AND j.unit_id IS NULL
     AND j.status='checking' AND j.attempts=attempt AND attempt>0
     AND nullif(a.credentials->>'access_token','') IS NOT NULL
     AND encode(sha256(convert_to(a.credentials->>'access_token','UTF8')),'hex')=expected FOR UPDATE OF a;
 IF NOT FOUND THEN
    UPDATE lite_authorizations SET status='verify',reason='changed',updated_at=now(),lease_until=NULL,retry_at=NULL
      WHERE id=jid AND attempts=attempt AND status='checking' AND unit_id IS NULL;
    RETURN false;
 END IF;
 PERFORM id FROM lite_authorizations WHERE id=jid AND account_id=aid AND unit_id IS NULL
    AND status='checking' AND attempts=attempt FOR UPDATE;
 IF NOT FOUND THEN RETURN false; END IF;
 PERFORM lite_save_deleted_account(aid,'renew');
 RETURN true;
END;
$$;

-- Interactive OAuth has no known token. Only the provider's own response can
-- identify the account. Ambiguous, stale or mismatched identities stay pending.
CREATE FUNCTION lite_confirm_login_deletion(mail text, upstream_id text, started timestamptz, trace text)
RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE
 a accounts;
 j lite_authorizations;
 found_ids bigint[];
BEGIN
 PERFORM set_config('lite.trace_id',trace,true);
 IF started IS NULL OR (mail='' AND upstream_id='') THEN RETURN false; END IF;
 SELECT array_agg(id) INTO found_ids FROM lite_account_names n
 WHERE n.removed_at IS NULL AND (mail='' OR lower(n.email)=lower(mail))
   AND (upstream_id='' OR EXISTS(SELECT FROM accounts x WHERE x.id=n.id AND x.credentials->>'chatgpt_account_id'=upstream_id));
 IF cardinality(found_ids)>1 THEN RETURN false; END IF;
 IF cardinality(found_ids)=1 THEN
    SELECT * INTO a FROM accounts WHERE id=found_ids[1] AND platform='openai' AND type='oauth'
       AND parent_account_id IS NULL AND deleted_at IS NULL AND created_at<=started
       AND (mail='' OR lower(coalesce(nullif(credentials->>'email',''),extra->>'email_address',extra->>'email'))=lower(mail))
       AND (upstream_id='' OR credentials->>'chatgpt_account_id'=upstream_id) FOR UPDATE;
    IF NOT FOUND THEN RETURN false; END IF;
    PERFORM lite_save_deleted_account(a.id,'login');
    RETURN true;
 END IF;
 IF mail='' OR EXISTS(SELECT FROM lite_account_names n WHERE n.removed_at IS NULL AND lower(n.email)=lower(mail))
    OR (upstream_id<>'' AND EXISTS(SELECT FROM accounts x WHERE x.deleted_at IS NULL AND x.credentials->>'chatgpt_account_id'=upstream_id))
    THEN RETURN false; END IF;
 SELECT array_agg(t.id) INTO found_ids FROM lite_authorizations t JOIN lite_stock u ON u.id=t.unit_id
   WHERE u.product='account' AND u.state='reserved' AND lower(btrim(u.label))=lower(mail)
     AND t.account_id IS NULL AND t.status='waiting' AND t.created_at<=started;
 IF cardinality(found_ids) IS DISTINCT FROM 1 THEN RETURN false; END IF;
 SELECT * INTO j FROM lite_authorizations WHERE id=found_ids[1] AND status='waiting' AND account_id IS NULL FOR UPDATE;
 IF NOT FOUND THEN RETURN false; END IF;
 UPDATE lite_units SET reserved_at=NULL,void_at=now()
   WHERE id=j.unit_id AND lower(btrim(label))=lower(mail) AND reserved_at IS NOT NULL AND used_at IS NULL
     AND void_at IS NULL AND order_id IN (SELECT id FROM lite_orders WHERE product='account');
 IF NOT FOUND THEN RETURN false; END IF;
 UPDATE lite_authorizations SET status='skipped',reason='account_deleted',updated_at=now() WHERE id=j.id;
 RETURN true;
END;
$$;

-- Already-consumed verification purchases have no redeemable stock. Keep the
-- original cash entry and distribute its cents across the matched recipients.
CREATE TABLE lite_verification_costs (
 unit_id bigint PRIMARY KEY REFERENCES lite_units ON DELETE CASCADE,
 phone_order bigint NOT NULL REFERENCES lite_order_records(id) ON DELETE CASCADE
);
CREATE INDEX lite_verification_batch ON lite_verification_costs(phone_order,unit_id);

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
   'phone_orders',s.phone_orders,'replacement_for',s.replacement_for) ORDER BY s.used_at DESC),'[]')
 FROM lite_priced_stock s WHERE s.account_id=aid AND (s.product='account' OR NOT EXISTS(
   SELECT FROM lite_phone_attribution p WHERE p.unit_id=s.id AND p.target_unit IS NOT NULL))
$$;

CREATE OR REPLACE FUNCTION lite_book_details() RETURNS jsonb LANGUAGE sql STABLE AS $$
 WITH active AS MATERIALIZED (SELECT * FROM lite_orders),
 units AS MATERIALIZED (SELECT u.id FROM lite_units u JOIN active o ON o.id=u.order_id),
 tasks AS MATERIALIZED (
   SELECT j.* FROM lite_authorizations j WHERE j.unit_id IS NULL OR j.unit_id IN (SELECT id FROM units)
 ), holds AS MATERIALIZED (
   SELECT e.* FROM lite_entitlements e JOIN units u ON u.id=e.unit_id JOIN tasks j ON j.id=e.job_id
 )
 SELECT jsonb_build_object(
  'orders',coalesce((SELECT jsonb_agg(o ORDER BY o.id DESC) FROM lite_order_summary o JOIN active a ON a.id=o.id),'[]'),
  'deleted_orders',coalesce((SELECT jsonb_agg(to_jsonb(o)||to_jsonb(t) ORDER BY t.deleted_at DESC)
    FROM lite_order_summary o JOIN lite_purchase_trash t ON t.order_id=o.id),'[]'),
  'stock',coalesce((SELECT jsonb_agg(s ORDER BY id DESC) FROM lite_priced_stock s),'[]'),
  'cash',coalesce((SELECT jsonb_agg(t ORDER BY occurred_at DESC,id DESC) FROM (
    SELECT c.id,c.order_id,c.amount,c.method,c.occurred_at,c.transaction_no,c.payment_fee,
      o.shop,o.merchant_order,o.product,o.currency,o.merchant_id
    FROM lite_cash c JOIN active o ON c.order_id=o.id
  ) t),'[]'),
  'jobs',coalesce((SELECT jsonb_agg(j ORDER BY j.id DESC) FROM tasks j),'[]'),
  'accounts',coalesce((SELECT jsonb_agg(t ORDER BY id) FROM (
     SELECT a.*,d.snapshot AS deletion,EXISTS(SELECT FROM lite_account_events e WHERE e.account_id=a.id AND kind='check' AND after_value='degraded') AS ever_degraded
     FROM lite_account_names a LEFT JOIN lite_upstream_deletions d ON d.account_id=a.id
  ) t),'[]'),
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

-- Reserve only the selected stock, across orders, in one transaction. A second
-- tab, hidden order or stale selection must not partially consume the list.
CREATE FUNCTION lite_reserve_selected(p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 ids bigint[];
 n integer;
BEGIN
 IF jsonb_typeof(p->'unit_ids') IS DISTINCT FROM 'array' THEN RAISE EXCEPTION '请选择待登录的账号'; END IF;
 SELECT array_agg(v::bigint) INTO ids FROM jsonb_array_elements_text(p->'unit_ids') AS t(v);
 IF coalesce(cardinality(ids),0) NOT BETWEEN 1 AND 10000 OR cardinality(ids) IS DISTINCT FROM (p->>'quantity')::int
   OR cardinality(ids)<>(SELECT count(DISTINCT id) FROM unnest(ids) id) THEN RAISE EXCEPTION '请选择不重复的待登录账号'; END IF;
 PERFORM id FROM lite_order_records WHERE id IN (SELECT order_id FROM lite_units WHERE id=ANY(ids)) ORDER BY id FOR UPDATE;
 WITH chosen AS (
    SELECT u.id FROM lite_units u JOIN lite_orders o ON o.id=u.order_id
     WHERE u.id=ANY(ids) AND o.product='account' AND u.used_at IS NULL AND u.reserved_at IS NULL
       AND u.void_at IS NULL AND u.delivered_at IS NOT NULL AND (u.expires_at IS NULL OR u.expires_at>now())
     ORDER BY u.id FOR UPDATE OF u
 ), reserved AS (
    UPDATE lite_units u SET reserved_at=now() FROM chosen c WHERE u.id=c.id RETURNING u.*
 )
 INSERT INTO lite_authorizations(unit_id,proposed_name,status,batch_id)
 SELECT u.id,coalesce(nullif(u.suggested_name,''),concat(o.shop,'-',o.id,'-',u.ordinal)),'waiting',
        current_setting('lite.trace_id')::uuid
  FROM reserved u JOIN lite_orders o ON o.id=u.order_id ORDER BY array_position(ids,u.id);
 GET DIAGNOSTICS n=ROW_COUNT;
 IF n<>cardinality(ids) THEN RAISE EXCEPTION '所选库存已变化，请刷新后重新选择'; END IF;
 RETURN n;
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
 ELSIF op IN ('deliver','replace') THEN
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

CREATE OR REPLACE FUNCTION lite_command(request uuid,op text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 affected bigint[];
BEGIN
 IF EXISTS(SELECT FROM lite_operations WHERE request_id=request) THEN
   RETURN lite_apply_command(request,op,p);
 END IF;
 SELECT ARRAY(
   SELECT (p->>'order_id')::bigint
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

 SELECT id INTO payment FROM lite_cash WHERE order_id=oid FOR UPDATE;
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

CREATE OR REPLACE FUNCTION lite_inventory(action text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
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
       UPDATE lite_units SET reserved_at=now() WHERE id IN (SELECT id FROM chosen) RETURNING id,ordinal,suggested_name
    )
    INSERT INTO lite_authorizations(unit_id,proposed_name,status,batch_id)
      SELECT id,CASE WHEN nullif(btrim(p->>'prefix'),'') IS NULL AND nullif(btrim(suggested_name),'') IS NOT NULL
                     THEN suggested_name ELSE concat(coalesce(nullif(btrim(p->>'prefix'),''),o.shop),'-',o.id,'-',ordinal) END,
             'waiting',nullif(current_setting('lite.trace_id',true),'')::uuid FROM allocated;
    GET DIAGNOSTICS n=ROW_COUNT;
    IF n<>q THEN RAISE EXCEPTION '可用库存不足，请刷新后重试'; END IF;
    RETURN o.id;
 END IF;
 IF jid IS NOT NULL THEN
    SELECT * INTO j FROM lite_authorizations WHERE id=jid AND status NOT IN ('done','skipped','checking') FOR UPDATE;
    IF NOT FOUND THEN RAISE EXCEPTION '任务已处理或正在运行'; END IF;
    uid:=j.unit_id;
    IF action IN ('pause','skip','resume','retry') THEN
       IF action='retry' AND j.status<>'failed' OR action='resume' AND j.status<>'paused' THEN RAISE EXCEPTION '任务状态已变化'; END IF;
       UPDATE lite_authorizations SET status=CASE WHEN action='skip' THEN 'skipped' WHEN action='pause' THEN 'paused'
           WHEN unit_id IS NULL THEN 'renew' ELSE 'waiting' END,updated_at=now(),reason='',lease_until=NULL,retry_at=NULL,retry_count=0 WHERE id=jid;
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

DROP TABLE lite_purchase_sets, lite_allocations;

CREATE OR REPLACE FUNCTION lite_request_authorization() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.platform='openai' AND NEW.type='oauth' AND NEW.deleted_at IS NULL AND NEW.parent_account_id IS NULL THEN
    IF NEW.status='error' AND NEW.error_message LIKE 'HTTP 401%' AND
      (OLD.status IS DISTINCT FROM NEW.status OR OLD.error_message IS DISTINCT FROM NEW.error_message) THEN
       INSERT INTO lite_authorizations(account_id,status,reason)
         VALUES(NEW.id,'renew','401') ON CONFLICT DO NOTHING;
    ELSIF NEW.status='active' AND OLD.status='error' THEN
       UPDATE lite_authorizations SET status='done',reason='verified',updated_at=now(),retry_at=NULL,retry_count=0
         WHERE account_id=NEW.id AND unit_id IS NULL AND status NOT IN ('done','skipped','checking');
    ELSIF NEW.credentials->>'access_token' IS DISTINCT FROM OLD.credentials->>'access_token' THEN
       UPDATE lite_authorizations SET status='verify',reason='verify',updated_at=now(),lease_until=NULL,retry_count=0,retry_at=NULL
         WHERE account_id=NEW.id AND unit_id IS NULL AND status IN ('waiting','failed','renew');
    END IF;
 END IF;
 RETURN NULL;
END;
$$;
