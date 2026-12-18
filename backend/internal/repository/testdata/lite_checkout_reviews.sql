BEGIN;
DO $$
DECLARE
 o bigint; cid bigint; t uuid:=gen_random_uuid(); req uuid:=gen_random_uuid();
 link text:='https://www.16688.com.cn/goods/G12300000';
 draft jsonb:='{"platform":"16688","source_id":"checkout-review","shop":"结算核对","product":"account","quantity":3,"title":"测试采购","method":"wechat","currency":"CNY","unit_price":650}';
 sample jsonb; p jsonb; bad jsonb; bill jsonb; snapshot jsonb;
BEGIN
 o:=lite_run_command(gen_random_uuid(),'order',draft||jsonb_build_object('url',link,
  'store_price',650,'lookup_trace',gen_random_uuid(),'store_estimate',jsonb_build_object('total',2005)),'purchase');
 sample:=jsonb_build_object('result',jsonb_build_object('trace_id',t,'checked_at',now(),'pending',false,
     'stock',jsonb_build_object('state','ready'),'minimum',1,'maximum',3,
     'payment',jsonb_build_object('state','ready'),'methods',jsonb_build_array('alipay')),
     'estimates','[{"choice":{"method":"alipay","quantity":3},"progress":{"state":"ready"},
       "amount":{"total":1998,"fee":"0.5443","buyer_fee":true}}]'::jsonb);
 INSERT INTO lite_market_lookups VALUES(link,1,now()+interval '15 minutes',sample);
 p:=jsonb_build_object('order_id',o,'method','alipay','quantity',3,'review_trace',t,'expected_total',1998,'accept_changes',true);
 FOREACH bad IN ARRAY ARRAY['{"accept_changes":false}'::jsonb,'{"expected_total":2005}'::jsonb,'{"method":"wechat"}'::jsonb,
   '{"quantity":2}'::jsonb,'{"quantity":4}'::jsonb,jsonb_build_object('review_trace',gen_random_uuid())] LOOP
   BEGIN
     PERFORM lite_run_command(gen_random_uuid(),'checkout',p||bad,'purchase');
     RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='stale or changed quote accepted '||bad;
   EXCEPTION WHEN raise_exception THEN NULL; END;
 END LOOP;
 UPDATE lite_market_lookups SET snapshot=jsonb_set(sample,'{result,checked_at}',to_jsonb(now()-interval '6 minutes'))
 WHERE lite_market_lookups.link='https://www.16688.com.cn/goods/G12300000';
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'checkout',p,'purchase');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='stale quote accepted';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 IF EXISTS(SELECT FROM lite_checkout_attempts WHERE order_id=o) THEN RAISE EXCEPTION 'partial handoff'; END IF;
 UPDATE lite_market_lookups SET snapshot=sample WHERE lite_market_lookups.link='https://www.16688.com.cn/goods/G12300000';
 PERFORM lite_run_command(req,'checkout',p,'purchase');
 DELETE FROM lite_market_lookups WHERE lite_market_lookups.link='https://www.16688.com.cn/goods/G12300000';
 PERFORM lite_run_command(req,'checkout',p,'purchase');
 SELECT id INTO STRICT cid FROM lite_checkout_attempts WHERE order_id=o;
 snapshot:=lite_book_details();
 IF (snapshot->'checkout_reviews'->cid::text->>'fee')::numeric IS DISTINCT FROM 0.5443
    OR (snapshot->'quotes'->o::text->>'total')::bigint IS DISTINCT FROM 2005
    OR (snapshot->'checkout_reviews'->cid::text->>'total')::bigint IS DISTINCT FROM 1998
    OR (SELECT count(*) FROM lite_activity WHERE order_id=o AND step='checkout_review' AND info->>'lookup_trace'=t::text)<>1
    OR EXISTS(SELECT FROM lite_cash WHERE order_id=o)
 THEN RAISE EXCEPTION 'missing checkout trail'; END IF;
 bill:=jsonb_build_object('order_id',o,'method','wechat','currency','CNY','merchant_order','TEST-BILL',
    'transaction_no','CHECKOUT-TX','payer','personal','operator_name','tester','payee','demo','amount',2005);
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'pay',bill,'purchase');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='bill differs from handoff';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 PERFORM lite_run_command(gen_random_uuid(),'pay',bill||'{"accept_changes":true}','purchase');
 IF (SELECT sum(amount) FROM lite_cash WHERE order_id=o) IS DISTINCT FROM 2005 THEN RAISE EXCEPTION 'incorrect payment'; END IF;
 RAISE NOTICE 'stale, changed, split channel, receipt and handoff replay passed';
END;$$;
ROLLBACK;
