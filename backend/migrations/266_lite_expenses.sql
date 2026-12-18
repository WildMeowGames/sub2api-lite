CREATE TABLE lite_vouchers (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    cash_id bigint NOT NULL REFERENCES lite_cash,
    mime text NOT NULL CHECK(mime IN ('image/png','image/jpeg','application/pdf')),
    content bytea NOT NULL CHECK(octet_length(content) BETWEEN 1 AND 8388608),
    uploaded_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX lite_voucher_unique ON lite_vouchers(cash_id,sha256(content));
CREATE TABLE lite_cash_audit (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, cash_id bigint NOT NULL REFERENCES lite_cash,
    previous text NOT NULL, updated text NOT NULL, recorded_at timestamptz NOT NULL DEFAULT now()
);

CREATE FUNCTION lite_expense(action text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 cid bigint:=(p->>'claim_id')::bigint;
 txid bigint:=(p->>'cash_id')::bigint;
 prev text;
 n int;
BEGIN
 IF action='voucher' THEN
    SELECT voucher INTO STRICT prev FROM lite_cash WHERE id=txid FOR UPDATE;
    UPDATE lite_cash SET voucher=btrim(p->>'voucher') WHERE id=txid;
    INSERT INTO lite_cash_audit(cash_id,previous,updated) VALUES(txid,prev,btrim(p->>'voucher'));
    RETURN txid;
 ELSIF action='claim' THEN
    IF jsonb_array_length(p->'ids') IS NULL OR jsonb_array_length(p->'ids')=0 THEN RAISE EXCEPTION '请勾选要报销的流水'; END IF;
    INSERT INTO lite_claims DEFAULT VALUES RETURNING id INTO cid;
    UPDATE lite_cash c SET claim_id=cid WHERE id IN (SELECT value::bigint FROM jsonb_array_elements_text(p->'ids'))
      AND claim_id IS NULL AND payer='personal' AND (btrim(voucher)<>'' OR EXISTS(SELECT FROM lite_vouchers WHERE cash_id=c.id));
    GET DIAGNOSTICS n=ROW_COUNT;
    IF n<>jsonb_array_length(p->'ids') THEN RAISE EXCEPTION '包含公司付款、缺少凭证或已列单的流水'; END IF;
    IF (SELECT count(DISTINCT (currency,operator_name)) FROM lite_orders o JOIN lite_cash c ON c.order_id=o.id WHERE claim_id=cid)>1 THEN
       RAISE EXCEPTION '请按同一币种和经办人列单'; END IF;
    RETURN cid;
 ELSIF action='settle' THEN
    UPDATE lite_claims SET settled_at=now() WHERE id=cid AND settled_at IS NULL;
    IF NOT FOUND THEN RAISE EXCEPTION '报销单不存在或已结清'; END IF;
    RETURN cid;
 END IF;
 RAISE EXCEPTION '无效的财务操作';
END;
$$;

CREATE FUNCTION lite_command(request uuid,op text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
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
 ELSIF op IN ('voucher','claim','settle') THEN
    result_id:=lite_expense(op,p);
 ELSE RAISE EXCEPTION '未知操作';
 END IF;
 UPDATE lite_operations SET result=result_id WHERE request_id=request;
 RETURN result_id;
END;
$$;

-- Only owner-facing display fields. Never serialize account records or voucher contents.
CREATE VIEW lite_account_names AS
 SELECT a.id,a.name,coalesce(nullif(a.credentials->>'email',''),a.extra->>'email_address',a.extra->>'email','') email,
    a.created_at,a.status,a.schedulable,a.disabled_at,a.disable_reason,NULL::timestamptz AS removed_at,NULL::timestamptz AS upstream_at
 FROM accounts a WHERE a.platform='openai' AND a.deleted_at IS NULL AND a.parent_account_id IS NULL
 UNION ALL SELECT account_id,name,email,NULL,'removed',false,NULL,NULL,removed_at,upstream_at FROM lite_removed;

CREATE FUNCTION lite_books() RETURNS jsonb LANGUAGE sql STABLE AS $$
 SELECT jsonb_build_object(
  'orders',coalesce((SELECT jsonb_agg(o ORDER BY id DESC) FROM lite_order_summary o),'[]'),
  'stock',coalesce((SELECT jsonb_agg(s ORDER BY id DESC) FROM lite_stock s),'[]'),
  'cash',coalesce((SELECT jsonb_agg(t ORDER BY occurred_at DESC,id DESC) FROM (
    SELECT c.*,o.shop,o.merchant_order,o.product,o.currency,o.merchant_id,cl.issued_at,cl.settled_at,
      ARRAY(SELECT id FROM lite_vouchers WHERE cash_id=c.id ORDER BY id) AS files
    FROM lite_cash c JOIN lite_orders o ON c.order_id=o.id LEFT JOIN lite_claims cl ON cl.id=c.claim_id
  ) t),'[]'),
  'jobs',coalesce((SELECT jsonb_agg(j ORDER BY j.id DESC) FROM lite_authorizations j),'[]'),
  'allocations',coalesce((SELECT jsonb_agg(f) FROM lite_allocations f),'[]'),
  'accounts',coalesce((SELECT jsonb_agg(t ORDER BY id) FROM (
     SELECT a.*,EXISTS(SELECT FROM lite_account_events e WHERE e.account_id=a.id AND kind='check' AND after_value='degraded') AS ever_degraded
     FROM lite_account_names a
  ) t),'[]')
 )
$$;
