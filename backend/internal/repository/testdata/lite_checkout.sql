BEGIN;
DO $$
DECLARE
 o bigint; first_id bigint; second_id bigint; r bigint; req uuid:=gen_random_uuid(); p jsonb;
 draft jsonb:='{"platform":"16688","source_id":"test-only","shop":"测试商家","product":"account","quantity":3,"title":"测试采购","url":"https://www.16688.com.cn/goods/G123","method":"wechat","currency":"CNY","unit_price":650}';
BEGIN
 o:=lite_command(gen_random_uuid(),'order',draft);
 p:=jsonb_build_object('order_id',o);
 PERFORM lite_run_command(req,'checkout',p,'purchase');
 PERFORM lite_run_command(req,'checkout',p,'purchase');
 SELECT id INTO STRICT first_id FROM lite_checkout_attempts WHERE order_id=o;
 IF lite_book_details()->'checkouts'->(o::text)->>'state'<>'unconfirmed'
   OR EXISTS(SELECT FROM lite_cash WHERE order_id=o) OR EXISTS(SELECT FROM lite_units WHERE order_id=o)
   OR NOT EXISTS(SELECT FROM lite_activity WHERE trace_id=req::text AND step='checkout_state' AND outcome='attention')
   THEN RAISE EXCEPTION 'checkout did not persist a distinct local observation'; END IF;
 BEGIN
   PERFORM lite_command(gen_random_uuid(),'checkout',p);
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='accepted second tab';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 BEGIN
   PERFORM lite_command(gen_random_uuid(),'cancel',p);
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='cancelled an unresolved checkout';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 p:=p||jsonb_build_object('previous_checkout',first_id);
 BEGIN
   PERFORM lite_command(gen_random_uuid(),'reset_checkout',p);
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='missed owner check';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 PERFORM lite_command(gen_random_uuid(),'reset_checkout',p||'{"checked_no_order":true}');
 PERFORM lite_command(gen_random_uuid(),'checkout',p);
 SELECT id INTO STRICT second_id FROM lite_checkout_attempts WHERE order_id=o AND state='unconfirmed';
 BEGIN
   PERFORM lite_command(gen_random_uuid(),'reset_checkout',p||'{"checked_no_order":true}');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='stale reset';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 PERFORM lite_command(gen_random_uuid(),'receipt',p||'{"merchant_order":"demo-checkout","currency":"CNY","platform":"16688","payment_state":"pending"}');
 SELECT id INTO STRICT r FROM lite_receipts WHERE order_id=o;
 IF (SELECT state FROM lite_checkout_attempts WHERE id=second_id)<>'identified' THEN RAISE EXCEPTION 'receipt not connected'; END IF;
 BEGIN
   PERFORM lite_command(gen_random_uuid(),'checkout',p||jsonb_build_object('previous_checkout',second_id));
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='opened known order';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 PERFORM lite_command(gen_random_uuid(),'pay',p||jsonb_build_object('receipt_id',r)||
   '{"currency":"CNY","merchant_order":"demo-checkout","amount":2005,"transaction_no":"demo-paid","payer":"personal","operator_name":"demo","payee":"demo","accept_changes":true}');
 IF (SELECT state FROM lite_checkout_attempts WHERE id=second_id)<>'paid'
    OR (SELECT state FROM lite_checkout_attempts WHERE id=first_id)<>'not_ordered'
    OR (SELECT count(*) FROM lite_cash WHERE order_id=o)<>1 OR (SELECT count(*) FROM lite_units WHERE order_id=o AND delivered_at IS NOT NULL)<>0
   THEN RAISE EXCEPTION 'reconciled wrong attempt or delivered early'; END IF;
 RAISE NOTICE 'handoff, stale tabs, explicit reset, receipt and payment reconciliation passed';
END;$$;
ROLLBACK;
