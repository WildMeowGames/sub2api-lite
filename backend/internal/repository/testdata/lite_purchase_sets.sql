BEGIN;
DO $$
DECLARE
 a bigint; b bigint; extra bigint; details jsonb;
 req uuid:=gen_random_uuid();
 draft jsonb:='{"platform":"manual","source_id":"bundle-A","shop":"甲店","product":"account","quantity":10,"title":"账号","method":"wechat","currency":"CNY"}';
 second_line jsonb;
 payment jsonb:='{"currency":"CNY","merchant_order":"ORDER-A","amount":6000,"transaction_no":"TX-A","payer":"personal","operator_name":"demo","payee":"A"}';
BEGIN
 a:=lite_run_command(gen_random_uuid(),'order',draft,'purchase');
 second_line:=draft||jsonb_build_object('with_order',a,'expected_members',1,'shop','乙店','source_id','bundle-B',
   'product','phone','title','接码权益','method','alipay','quantity',6);
 b:=lite_run_command(req,'order',second_line,'purchase');
 IF b<>lite_run_command(req,'order',second_line,'purchase') THEN RAISE EXCEPTION 'duplicate order'; END IF;
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'order',second_line,'purchase');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='accepted stale member count';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 IF (SELECT count(*) FROM lite_orders)<>2 OR (SELECT count(*) FROM lite_purchase_sets WHERE first_order=a)<>2
   OR (SELECT count(*) FROM lite_activity WHERE step='purchase_link' AND trace_id=req::text)<>2 THEN
    RAISE EXCEPTION 'order group linkage or duplicate request'; END IF;
 PERFORM lite_run_command(gen_random_uuid(),'pay',payment||jsonb_build_object('order_id',a),'finance');
 PERFORM lite_buy('deliver',jsonb_build_object('order_id',a,'quantity',10));
 IF EXISTS(SELECT FROM lite_units WHERE order_id=b) OR (SELECT count(*) FROM lite_cash)<>1
   OR NOT EXISTS(SELECT FROM lite_order_summary WHERE id=b AND status='pending') THEN RAISE EXCEPTION 'billing leaked across orders'; END IF;
 PERFORM lite_run_command(gen_random_uuid(),'pay',payment||jsonb_build_object('order_id',b,'merchant_order','ORDER-B',
   'transaction_no','TX-B','amount',650,'payee','B'),'finance');
 PERFORM lite_buy('deliver',jsonb_build_object('order_id',b,'quantity',6));
 details:=lite_book_details();
 IF (details->'purchase_sets'->>(b::text))::bigint<>a OR (details->'purchase_sets'->>(a::text))::bigint<>a
    OR (SELECT count(*) FROM lite_stock WHERE state='ready' AND product='account')<>10
    OR (SELECT count(*) FROM lite_stock WHERE state='ready' AND product='phone')<>6
    OR EXISTS(SELECT FROM accounts) OR EXISTS(SELECT FROM lite_authorizations)
    OR (SELECT sum(amount) FROM lite_cash)<>6650 THEN RAISE EXCEPTION 'independent stock'; END IF;
 extra:=lite_run_command(gen_random_uuid(),'order',draft||jsonb_build_object('with_order',b,'expected_members',2),'purchase');
 PERFORM lite_run_command(gen_random_uuid(),'cancel',jsonb_build_object('order_id',extra),'purchase');
 IF NOT EXISTS(SELECT FROM lite_purchase_sets WHERE order_id=extra AND first_order=a)
    OR (SELECT count(*) FROM lite_order_summary WHERE status='delivered')<>2 THEN RAISE EXCEPTION 'cancelled sibling'; END IF;
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'order',draft||jsonb_build_object('with_order',extra,'expected_members',3),'purchase');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='appended via cancelled order';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 RAISE NOTICE 'two suppliers, partial payment, 10 account units, 6 phone units, no automatic activation and duplicate prevention passed';
END;$$;
ROLLBACK;
