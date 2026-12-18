-- Local orders capture an offer. Payment and delivery are separate observations.
CREATE TABLE lite_merchants (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    platform text NOT NULL, external_id text NOT NULL CHECK (btrim(external_id)<>''),
    name text NOT NULL CHECK (btrim(name)<>''),
    UNIQUE(platform,external_id)
);

CREATE TABLE lite_orders (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    merchant_id bigint NOT NULL REFERENCES lite_merchants,
    shop text NOT NULL, product text NOT NULL CHECK(product IN ('account','phone','fee')),
    title text NOT NULL, url text NOT NULL DEFAULT '', currency text NOT NULL CHECK(currency IN ('CNY','USD','HKD','EUR')),
    quantity int NOT NULL CHECK(quantity BETWEEN 1 AND 10000),
    unit_price bigint CHECK(unit_price>=0), method text NOT NULL CHECK(method IN ('wechat','alipay','other')),
    created_at timestamptz NOT NULL DEFAULT now(), cancelled_at timestamptz,
    merchant_order text CHECK(btrim(merchant_order)<>''), paid_at timestamptz,
    UNIQUE(merchant_id,merchant_order)
);

CREATE TABLE lite_claims (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    issued_at timestamptz NOT NULL DEFAULT now(), settled_at timestamptz
);

-- Store unsigned integer minor units. A refund is a new row linked to its payment.
CREATE TABLE lite_cash (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id bigint NOT NULL REFERENCES lite_orders,
    refund_of bigint REFERENCES lite_cash,
    transaction_no text NOT NULL CHECK(btrim(transaction_no)<>''), method text NOT NULL,
    amount bigint NOT NULL CHECK(amount BETWEEN 1 AND 999999999999),
    payer text NOT NULL CHECK(payer IN ('personal','company')),
    payee text NOT NULL CHECK(btrim(payee)<>''), operator_name text NOT NULL CHECK(btrim(operator_name)<>''),
    project text NOT NULL DEFAULT '', occurred_at timestamptz NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT now(),
    voucher text NOT NULL DEFAULT '', claim_id bigint REFERENCES lite_claims,
    UNIQUE(method,transaction_no)
);
CREATE UNIQUE INDEX lite_cash_one_payment ON lite_cash(order_id) WHERE refund_of IS NULL;
CREATE INDEX lite_cash_refunds ON lite_cash(refund_of);
CREATE TABLE lite_units (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id bigint NOT NULL REFERENCES lite_orders, ordinal int NOT NULL CHECK(ordinal>0),
    label text NOT NULL DEFAULT '', delivered_at timestamptz, expires_at timestamptz, validity_hours int CHECK(validity_hours>0),
    reserved_at timestamptz, used_at timestamptz, void_at timestamptz, account_id bigint,
    replacement_for bigint UNIQUE REFERENCES lite_units,
    UNIQUE(order_id,ordinal),CHECK(used_at IS NULL OR delivered_at IS NOT NULL)
);
CREATE INDEX lite_units_account ON lite_units(account_id) WHERE account_id IS NOT NULL;
CREATE TABLE lite_allocations (
    payment_id bigint NOT NULL REFERENCES lite_cash,
    target_order bigint NOT NULL REFERENCES lite_orders,
    amount bigint NOT NULL CHECK(amount>0), created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY(payment_id,target_order)
);
CREATE TABLE lite_operations (
    request_id uuid PRIMARY KEY, action text NOT NULL, fingerprint bytea NOT NULL,
    result bigint, created_at timestamptz NOT NULL DEFAULT now()
);

CREATE VIEW lite_order_summary AS
 SELECT o.*,m.external_id,m.platform,coalesce(u.delivered,0) AS delivered,coalesce(u.used,0) AS used,
   c.id AS payment_id,c.amount AS paid,coalesce(f.refunded,0) AS refunded,c.amount-coalesce(f.refunded,0) AS net,
   CASE WHEN o.cancelled_at IS NOT NULL THEN 'cancelled' WHEN c.id IS NULL THEN 'pending'
      WHEN f.refunded=c.amount THEN 'refunded' WHEN o.product='fee' OR u.delivered>=o.quantity THEN 'delivered'
      WHEN u.delivered>0 THEN 'partial' ELSE 'paid' END AS status
 FROM lite_orders o JOIN lite_merchants m ON m.id=o.merchant_id
 LEFT JOIN lite_cash c ON c.order_id=o.id AND c.refund_of IS NULL
 LEFT JOIN (SELECT refund_of,sum(amount) AS refunded FROM lite_cash GROUP BY refund_of) f ON f.refund_of=c.id
 LEFT JOIN (SELECT order_id,count(delivered_at) FILTER (WHERE replacement_for IS NULL) AS delivered,
    count(used_at) AS used FROM lite_units GROUP BY order_id) u ON u.order_id=o.id;

CREATE VIEW lite_stock AS
 SELECT u.*,o.product,o.shop,o.merchant_id,o.currency,o.paid_at,o.merchant_order,
  CASE WHEN u.void_at IS NOT NULL THEN 'void' WHEN u.used_at IS NOT NULL THEN 'used'
       WHEN u.delivered_at IS NULL THEN 'pending' WHEN u.expires_at<=now() THEN 'expired'
       WHEN u.reserved_at IS NOT NULL THEN 'reserved' ELSE 'ready' END AS state,
  CASE WHEN replacement_for IS NOT NULL THEN 0 ELSE trunc(o.net/o.quantity)+
    CASE WHEN u.ordinal<=mod(o.net,o.quantity) THEN 1 ELSE 0 END END AS cost
 FROM lite_units u JOIN lite_order_summary o ON o.id=u.order_id;

CREATE FUNCTION lite_buy(action text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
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
 v text;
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
 IF action='cancel' AND o.paid_at IS NULL THEN
    UPDATE lite_orders SET cancelled_at=now() WHERE id=oid;
    RETURN oid;
 END IF;
 IF action='pay' AND o.paid_at IS NULL THEN
    IF at_time>now()+interval '1 minute' OR p->>'currency' IS DISTINCT FROM o.currency THEN RAISE EXCEPTION '请核对付款时间和币种'; END IF;
    IF btrim(coalesce(p->>'merchant_order',''))='' THEN RAISE EXCEPTION '请填写商家订单号'; END IF;
    UPDATE lite_orders SET merchant_order=btrim(p->>'merchant_order'),paid_at=at_time WHERE id=oid;
    INSERT INTO lite_cash(order_id,transaction_no,amount,method,payer,payee,operator_name,project,occurred_at,voucher)
     VALUES(oid,btrim(p->>'transaction_no'),money,o.method,p->>'payer',btrim(p->>'payee'),btrim(p->>'operator_name'),
       coalesce(p->>'project',''),at_time,coalesce(p->>'voucher',''));
    IF o.product<>'fee' THEN
      INSERT INTO lite_units(order_id,ordinal) SELECT oid,i FROM generate_series(1,o.quantity) i;
    END IF;
    RETURN oid;
 END IF;
 IF o.paid_at IS NULL THEN RAISE EXCEPTION '请先核对实付'; END IF;
 SELECT * INTO STRICT c FROM lite_cash WHERE order_id=oid AND refund_of IS NULL;
 SELECT c.amount-coalesce(sum(amount),0) INTO mid FROM lite_cash WHERE refund_of=c.id;
 IF action='refund' THEN
    IF money>mid OR at_time<o.paid_at OR at_time>now()+interval '1 minute' THEN RAISE EXCEPTION '退款超过实付余额或时间无效'; END IF;
    IF (SELECT sum(amount) FROM lite_allocations WHERE payment_id=c.id)>mid-money THEN RAISE EXCEPTION '请先调整已分摊的金额'; END IF;
    INSERT INTO lite_cash(order_id,refund_of,transaction_no,amount,method,payer,payee,operator_name,project,occurred_at,voucher)
     VALUES(oid,c.id,btrim(p->>'transaction_no'),money,c.method,c.payer,c.payee,c.operator_name,c.project,at_time,coalesce(p->>'voucher',''));
    IF money=mid THEN UPDATE lite_units SET void_at=now(),reserved_at=NULL WHERE order_id=oid AND used_at IS NULL; END IF;
 ELSIF action='deliver' AND o.product<>'fee' AND mid>0 THEN
    IF num IS NULL OR num<1 OR num>o.quantity OR at_time<o.paid_at THEN RAISE EXCEPTION '请核对交付时间和数量'; END IF;
    IF (p->>'expires_at')::timestamptz<=at_time THEN RAISE EXCEPTION '过期时间应晚于交付时间'; END IF;
    IF jsonb_array_length(p->'labels') NOT IN (0,num) THEN RAISE EXCEPTION '每行一个库存标识，行数应与交付数量一致'; END IF;
    WITH items AS (
       SELECT id,row_number() OVER(ORDER BY ordinal)::int - 1 AS n FROM lite_units
       WHERE order_id=oid AND delivered_at IS NULL AND void_at IS NULL ORDER BY ordinal LIMIT num
    )
    UPDATE lite_units u SET delivered_at=at_time,label=coalesce(btrim(p->'labels'->>i.n),''),
      expires_at=(p->>'expires_at')::timestamptz,validity_hours=(p->>'validity_hours')::integer
    FROM items i WHERE i.id=u.id;
    GET DIAGNOSTICS used_count=ROW_COUNT;
    IF used_count<>num THEN RAISE EXCEPTION '交付数量超出剩余数量，请刷新订单'; END IF;
 ELSIF action='replace' AND o.product='account' AND mid>0 THEN
    UPDATE lite_units SET void_at=now() WHERE id=dest AND order_id=oid AND delivered_at IS NOT NULL
       AND void_at IS NULL AND reserved_at IS NULL;
    IF NOT FOUND THEN RAISE EXCEPTION '该库存不能补发'; END IF;
    INSERT INTO lite_units(order_id,ordinal,label,delivered_at,replacement_for)
       SELECT oid,max(ordinal)+1,coalesce(p->>'label',''),now(),dest FROM lite_units WHERE order_id=oid;
 ELSIF action='allocate' AND o.product='fee' THEN
    IF NOT EXISTS(SELECT FROM lite_orders WHERE id=dest AND currency=o.currency AND product='account' AND paid_at IS NOT NULL)
        OR money<0 OR money IS NULL THEN RAISE EXCEPTION '请选择同币种的已付账号订单'; END IF;
    DELETE FROM lite_allocations WHERE payment_id=c.id AND target_order=dest;
    IF money+(SELECT coalesce(sum(amount),0) FROM lite_allocations WHERE payment_id=c.id)>mid THEN RAISE EXCEPTION '分摊金额超过实付余额'; END IF;
    IF money>0 THEN INSERT INTO lite_allocations(payment_id,target_order,amount) VALUES(c.id,dest,money); END IF;
 ELSE RAISE EXCEPTION '操作与当前订单状态不符，请刷新后重试';
 END IF;
 RETURN oid;
END;
$$;
