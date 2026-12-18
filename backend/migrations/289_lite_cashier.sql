-- A cashier URL grants access to a pending payment. Store only its encrypted
-- form and project just a boolean into the ordinary purchase overview.
CREATE TABLE lite_cashiers (
 order_id bigint PRIMARY KEY REFERENCES lite_orders,
 request_id uuid NOT NULL UNIQUE REFERENCES lite_operations(request_id),
 sealed_url text,
 observed text NOT NULL DEFAULT 'pending' CHECK (observed IN ('browser','pending','syncing','manual','received','paid','refunded','closed')),
 checked_at timestamptz,
 waiting_until timestamptz NOT NULL DEFAULT clock_timestamp()+interval '30 minutes'
);

CREATE FUNCTION lite_start_cashier(req uuid, p jsonb) RETURNS TABLE(oid bigint, acquired boolean)
LANGUAGE plpgsql AS $$
DECLARE
 previous lite_orders;
BEGIN
 -- Never send another create after a lost reply, including across tabs.
 PERFORM pg_advisory_xact_lock(hashtextextended(p->>'url', 289));
 SELECT o.* INTO previous FROM lite_orders o JOIN lite_cashiers c ON c.order_id=o.id
 WHERE c.request_id=req;
 IF FOUND THEN
   IF previous.url<>p->>'url' OR previous.quantity<>(p->>'quantity')::int OR previous.method<>p->>'method' THEN
     RAISE EXCEPTION '本次操作的商品、数量或支付方式已改变';
   END IF;
   RETURN QUERY SELECT previous.id,false;
   RETURN;
 END IF;
 SELECT o.* INTO previous FROM lite_orders o JOIN lite_cashiers c ON c.order_id=o.id
 JOIN lite_checkout_attempts a ON a.order_id=o.id AND a.state IN ('unconfirmed','identified')
 WHERE o.url=p->>'url' AND o.paid_at IS NULL AND o.cancelled_at IS NULL
   AND c.observed NOT IN ('closed','paid','refunded')
   AND coalesce((SELECT payment_state FROM lite_receipts WHERE order_id=o.id ORDER BY id DESC LIMIT 1),'pending') NOT IN ('closed','paid','refunded')
 ORDER BY o.id DESC LIMIT 1 FOR UPDATE OF o;
 IF FOUND THEN
   RETURN QUERY SELECT previous.id,false;
   RETURN;
 END IF;
 oid:=lite_run_command(req,'order',p,'purchase');
 PERFORM lite_checkout_transition('checkout',jsonb_build_object('order_id',oid));
 INSERT INTO lite_cashiers(order_id,request_id,observed)
 VALUES (oid,req,CASE WHEN (p->>'browser_checkout')::boolean THEN 'browser' ELSE 'pending' END);
 acquired:=true;
 RETURN NEXT;
END;
$$;

CREATE FUNCTION lite_finish_cashier(req uuid, trade text, sealed text, rejected boolean) RETURNS void
LANGUAGE plpgsql AS $$
DECLARE
 target bigint;
BEGIN
 PERFORM set_config('lite.trace_id',req::text,true);
 SELECT o.id INTO STRICT target FROM lite_orders o JOIN lite_cashiers c ON c.order_id=o.id
 WHERE c.request_id=req AND o.paid_at IS NULL AND o.cancelled_at IS NULL AND o.merchant_order IS NULL
   AND EXISTS(SELECT FROM lite_checkout_attempts a WHERE a.order_id=o.id AND a.state='unconfirmed')
 FOR UPDATE OF o;
 IF rejected THEN
   UPDATE lite_checkout_attempts SET state='not_ordered',resolved_at=clock_timestamp()
     WHERE order_id=target AND state='unconfirmed';
   UPDATE lite_orders SET cancelled_at=clock_timestamp() WHERE id=target;
 ELSE
   IF nullif(btrim(trade),'') IS NULL THEN RAISE EXCEPTION '缺少商家单号'; END IF;
   UPDATE lite_orders SET merchant_order=trade WHERE id=target;
   UPDATE lite_cashiers SET sealed_url=nullif(sealed,'') WHERE order_id=target;
 END IF;
END;
$$;

CREATE VIEW lite_pending_cashiers AS
 SELECT o.id, c.sealed_url FROM lite_orders o JOIN lite_cashiers c ON c.order_id=o.id
 WHERE o.paid_at IS NULL AND o.cancelled_at IS NULL AND o.merchant_order IS NOT NULL
   AND c.observed IN ('pending','manual') AND c.waiting_until>now() AND c.sealed_url IS NOT NULL AND NOT EXISTS (
     SELECT FROM lite_receipts r WHERE r.order_id=o.id AND r.payment_state IN ('paid','refunded','closed')
   );

-- A merchant observation can supply a receipt, never a local money movement.
CREATE FUNCTION lite_observe_cashier(oid bigint, result text, receipt jsonb) RETURNS void
LANGUAGE plpgsql AS $$
DECLARE
 o lite_orders;
 old_state text;
 prev lite_receipts;
BEGIN
 SELECT * INTO STRICT o FROM lite_orders WHERE id=oid FOR UPDATE;
 IF o.paid_at IS NOT NULL OR o.cancelled_at IS NOT NULL THEN RETURN; END IF;
 SELECT observed INTO STRICT old_state FROM lite_cashiers WHERE order_id=oid FOR UPDATE;
 IF old_state IN ('paid','refunded','closed') OR old_state='received' AND result NOT IN ('paid','refunded') THEN RETURN; END IF;
 IF result NOT IN ('manual','pending','syncing','received','paid','closed','refunded') THEN RAISE EXCEPTION '未知商家结果'; END IF;
 IF result IN ('paid','closed','refunded') THEN
   SELECT * INTO prev FROM lite_receipts WHERE order_id=oid ORDER BY id DESC LIMIT 1;
   IF prev.payment_state IN ('paid','closed','refunded') THEN RETURN; END IF;
   IF receipt->>'merchant_order' IS DISTINCT FROM o.merchant_order OR receipt->>'payment_state' IS DISTINCT FROM result THEN
     RAISE EXCEPTION '付款结果无法匹配原订单';
   END IF;
   IF prev.id IS NOT NULL THEN
     receipt:=jsonb_strip_nulls(jsonb_build_object('previous',prev.id,'amount',prev.amount,
        'transaction_no',prev.transaction_no,'payment_fee',prev.payment_fee,'delivered',prev.delivered,
        'quantity',prev.quantity,'paid_at',prev.paid_at)) || receipt;
   END IF;
   PERFORM lite_run_command(gen_random_uuid(),'receipt',receipt||jsonb_build_object(
     'order_id',oid,'currency',o.currency,'method',o.method,'platform',(SELECT platform FROM lite_merchants WHERE id=o.merchant_id)
   ),'purchase');
 END IF;
 UPDATE lite_cashiers SET observed=result,checked_at=clock_timestamp(),
   sealed_url=CASE WHEN result IN ('paid','refunded','closed') THEN NULL ELSE sealed_url END WHERE order_id=oid;
END;
$$;

ALTER FUNCTION lite_book_details() RENAME TO lite_book_before_cashier;
CREATE FUNCTION lite_book_details() RETURNS jsonb LANGUAGE sql STABLE AS $$
 SELECT lite_book_before_cashier()||jsonb_build_object('cashiers',
   coalesce((SELECT jsonb_object_agg(id,true) FROM lite_pending_cashiers),'{}'),
   'cashier_states',coalesce((SELECT jsonb_object_agg(c.order_id,CASE
      WHEN c.observed='browser' THEN 'browser'
      WHEN o.merchant_order IS NULL THEN CASE WHEN o.created_at>now()-interval '65 seconds' THEN 'submitting' ELSE 'unknown' END
      WHEN c.observed IN ('pending','syncing') AND c.waiting_until<=now() THEN 'manual'
      ELSE c.observed END) FROM lite_cashiers c
     JOIN lite_orders o ON o.id=c.order_id WHERE o.cancelled_at IS NULL AND o.paid_at IS NULL AND EXISTS (
       SELECT FROM lite_checkout_attempts a WHERE a.order_id=o.id AND a.state IN ('identified','unconfirmed')
     )),'{}'))
$$;
