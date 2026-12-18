-- Preserve each hand-off independently of the draft and the eventual bill.
-- Amounts come only from the server's own public catalogue checkpoint.
CREATE TABLE lite_checkout_reviews (
 checkout_id bigint PRIMARY KEY REFERENCES lite_checkout_attempts,
 method text NOT NULL CHECK (method IN ('wechat','alipay','other')),
 quantity integer NOT NULL CHECK (quantity BETWEEN 1 AND 10000),
 lookup_trace uuid,
 checked_at timestamptz,
 minimum integer, maximum integer,
 total bigint CHECK (total>0), fee numeric(16,6), buyer_fee boolean,
 changed boolean NOT NULL,
 CHECK ((total IS NULL)=(lookup_trace IS NULL) AND (total IS NULL)=(checked_at IS NULL))
);

ALTER FUNCTION lite_checkout(text,jsonb) RENAME TO lite_checkout_transition;
CREATE FUNCTION lite_checkout(op text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 oid bigint;
 o lite_orders;
 planned bigint;
 review lite_checkout_reviews;
 saved jsonb;
 detail jsonb;
 amount jsonb;
BEGIN
 -- The transition locks the order and rejects stale or duplicate windows.
 -- A rejected review rolls back the transition and its activity together.
 oid:=lite_checkout_transition(op,p);
 IF op<>'checkout' THEN RETURN oid; END IF;
 SELECT * INTO STRICT o FROM lite_orders WHERE id=oid;
 SELECT id INTO STRICT review.checkout_id FROM lite_checkout_attempts WHERE order_id=oid AND state='unconfirmed';
 review.quantity:=coalesce((p->>'quantity')::integer,o.quantity);
 review.method:=coalesce(p->>'method',o.method);
 SELECT total INTO planned FROM lite_order_quotes WHERE order_id=oid;
 planned:=coalesce(planned,o.unit_price*o.quantity);
 IF p->>'review_trace' IS NOT NULL THEN
   SELECT snapshot INTO saved FROM lite_market_lookups WHERE link=o.url AND expires_at>clock_timestamp()
     AND snapshot->'result'->>'trace_id'=p->>'review_trace' FOR SHARE;
   detail:=saved->'result';
   review.lookup_trace:=(detail->>'trace_id')::uuid;
   review.checked_at:=(detail->>'checked_at')::timestamptz;
   review.minimum:=(detail->>'minimum')::integer;
   review.maximum:=(detail->>'maximum')::integer;
   IF o.currency<>'CNY' OR review.checked_at IS NULL OR review.checked_at<clock_timestamp()-interval '5 minutes'
      OR review.checked_at>clock_timestamp()+interval '1 minute'
      OR detail->>'pending' IS DISTINCT FROM 'false'
      OR coalesce(detail->'stock'->>'state','') NOT IN ('ready','hidden')
      OR detail->'payment'->>'state' IS DISTINCT FROM 'ready'
      OR NOT coalesce((detail->'methods') ? review.method,false)
      OR review.quantity<review.minimum OR review.quantity>review.maximum THEN
     RAISE EXCEPTION '库存、支付方式或询价时间已变化，请重新核对';
   END IF;
   SELECT q->'amount' INTO amount FROM jsonb_array_elements(saved->'estimates') q
     WHERE q->'choice'->>'method'=review.method AND (q->'choice'->>'quantity')::integer=review.quantity
       AND q->'progress'->>'state'='ready';
   review.total:=(amount->>'total')::bigint;
   review.fee:=(amount->>'fee')::numeric;
   review.buyer_fee:=(amount->>'buyer_fee')::boolean;
   IF review.total IS NULL OR review.total IS DISTINCT FROM (p->>'expected_total')::bigint THEN
     RAISE EXCEPTION '整单金额已变化，请重新询价';
   END IF;
 ELSIF p->>'expected_total' IS NOT NULL THEN
   RAISE EXCEPTION '没有对应的整单询价，请重新核对';
 END IF;
 review.changed:=review.quantity<>o.quantity OR review.method<>o.method OR
    (review.total IS NOT NULL AND planned IS NOT NULL AND review.total<>planned);
 IF review.changed AND NOT coalesce((p->>'accept_changes')::boolean,false) THEN
   RAISE EXCEPTION '结算与采购计划有差异，请核对数量、方式和金额';
 END IF;
 INSERT INTO lite_checkout_reviews SELECT review.*;
 INSERT INTO lite_activity(scope,step,outcome,order_id,info)
 VALUES('purchase','checkout_review',CASE WHEN review.total IS NULL THEN 'attention' ELSE 'ok' END,oid,
   jsonb_strip_nulls(jsonb_build_object('checkout_id',review.checkout_id,'lookup_trace',review.lookup_trace,
    'method',review.method,'quantity',review.quantity,'observed_at',review.checked_at,
    'planned_minor',planned,'quoted_minor',review.total,'currency',o.currency,'changed',review.changed,
    'minimum',review.minimum,'maximum',review.maximum)));
 RETURN oid;
END;
$$;

-- If the actual amount happens to match the original plan but differs from
-- the last review it still needs an explicit acknowledgement.
ALTER FUNCTION lite_confirm_payment(jsonb) RENAME TO lite_confirm_planned_payment;
CREATE FUNCTION lite_confirm_payment(p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 o lite_orders;
 r lite_checkout_reviews;
BEGIN
 SELECT * INTO o FROM lite_orders WHERE id=(p->>'order_id')::bigint FOR UPDATE;
 SELECT v.* INTO r FROM lite_checkout_attempts a JOIN lite_checkout_reviews v ON v.checkout_id=a.id
 WHERE a.order_id=o.id AND a.state IN ('unconfirmed','identified') ORDER BY a.id DESC LIMIT 1;
 IF FOUND AND NOT coalesce((p->>'accept_changes')::boolean,false)
   AND (coalesce((p->>'quantity')::integer,o.quantity)<>r.quantity OR coalesce(p->>'method',o.method)<>r.method
     OR (p->>'amount')::bigint<>r.total) THEN
   RAISE EXCEPTION '实付与结算前的核对结果有差异，请确认后登记';
 END IF;
 RETURN lite_confirm_planned_payment(p);
END;
$$;

ALTER FUNCTION lite_book_details() RENAME TO lite_book_with_sources;
CREATE FUNCTION lite_book_details() RETURNS jsonb LANGUAGE sql STABLE AS $$
 SELECT lite_book_with_sources()||jsonb_build_object('checkout_reviews',
   coalesce((SELECT jsonb_object_agg(checkout_id,r) FROM lite_checkout_reviews r),'{}'))
$$;
