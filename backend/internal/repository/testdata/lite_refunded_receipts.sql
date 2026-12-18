BEGIN;
DO $$
DECLARE
 o bigint; r bigint; req uuid:=gen_random_uuid();
 draft jsonb:='{"platform":"manual","source_id":"refund-only","shop":"甲","product":"phone","quantity":3,"title":"退款核对","method":"alipay","currency":"CNY"}';
 paid jsonb:='{"transaction_no":"DEMO-PAY","merchant_order":"DEMO-ORDER","amount":1998,"currency":"CNY","payer":"company","payee":"test","operator_name":"demo","method":"alipay"}';
 receipt jsonb; adjustment jsonb; bad jsonb;
BEGIN
 o:=lite_command(gen_random_uuid(),'order',draft);
 receipt:=paid||jsonb_build_object('platform','manual','order_id',o,'quantity',3,'delivered',3,
    'payment_state','refunded','payment_fee','0.5443','paid_at',now()-interval '3 days');
 PERFORM lite_command(gen_random_uuid(),'receipt',receipt);
 SELECT id INTO STRICT r FROM lite_receipts WHERE order_id=o;
 paid:=paid||jsonb_build_object('order_id',o,'at',now()-interval '3 days','receipt_id',r);
 adjustment:=jsonb_build_object('amount',1998,'transaction_no','DEMO-REFUND','confirmed',true,'at',now()-interval '2 days','voucher','demo-refund');
 BEGIN
   PERFORM lite_command(gen_random_uuid(),'cancel',jsonb_build_object('order_id',o));
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='cancelled a refunded order';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 FOREACH bad IN ARRAY ARRAY['{}'::jsonb,jsonb_build_object('refund',adjustment-'confirmed'),
   jsonb_build_object('refund',adjustment||'{"amount":1999}'),
   jsonb_build_object('refund',adjustment||'{"transaction_no":"DEMO-PAY"}'),
   jsonb_build_object('refund',adjustment||jsonb_build_object('at',now()-interval '4 days')),
   jsonb_build_object('refund',adjustment||jsonb_build_object('at',now()+interval '2 days')),
   jsonb_build_object('refund',adjustment,'confirm_delivery',true)] LOOP
   BEGIN
     PERFORM lite_run_command(gen_random_uuid(),'pay',paid||bad,'finance');
     RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='accepted invalid refund';
   EXCEPTION WHEN raise_exception THEN NULL; END;
 END LOOP;
 IF EXISTS(SELECT FROM lite_cash WHERE order_id=o) OR EXISTS(SELECT FROM lite_units WHERE order_id=o)
    OR EXISTS(SELECT FROM lite_activity WHERE order_id=o AND step IN ('payment_posted','refund_posted'))
 THEN RAISE EXCEPTION 'partial write survived rejected refund'; END IF;
 paid:=paid||jsonb_build_object('refund',adjustment,'confirm_delivery',false);
 PERFORM lite_run_command(req,'pay',paid,'finance');
 PERFORM lite_run_command(req,'pay',paid,'finance');
 IF NOT EXISTS(SELECT FROM lite_order_summary s WHERE id=o AND status='refunded' AND net=0 AND s.paid=1998 AND refunded=1998)
   OR (SELECT count(*) FROM lite_cash WHERE order_id=o)<>2
   OR (SELECT count(*) FROM lite_stock WHERE order_id=o AND state='void' AND delivered_at IS NULL)<>3
   OR NOT EXISTS(SELECT FROM lite_cash c JOIN lite_cash f ON c.id=f.refund_of WHERE c.order_id=o
     AND c.payment_fee=0.5443 AND f.voucher='demo-refund' AND f.occurred_at>c.occurred_at)
   OR (SELECT count(*) FROM lite_activity WHERE trace_id=req::text AND step IN ('payment_posted','refund_posted'))<>2
 THEN RAISE EXCEPTION 'full refund and audit'; END IF;
 o:=lite_command(gen_random_uuid(),'order',draft);
 PERFORM lite_command(gen_random_uuid(),'receipt',receipt||jsonb_build_object('order_id',o,'transaction_no','SECOND-PAY','merchant_order','SECOND'));
 SELECT id INTO STRICT r FROM lite_receipts WHERE order_id=o;
 paid:=paid||jsonb_build_object('receipt_id',r,'order_id',o,'transaction_no','SECOND-PAY','merchant_order','SECOND',
    'refund',adjustment||'{"amount":666,"transaction_no":"SECOND-REFUND"}');
 PERFORM lite_run_command(gen_random_uuid(),'pay',paid,'finance');
 IF NOT EXISTS(SELECT FROM lite_order_summary WHERE id=o AND net=1332 AND delivered=0 AND status='paid')
    OR EXISTS(SELECT FROM lite_stock WHERE order_id=o AND state<>'pending')
 THEN RAISE EXCEPTION 'partial refund implicitly delivered'; END IF;
 RAISE NOTICE 'full and partial refunds, duplicate and rejected pair, no automatic delivery passed';
END;$$;
ROLLBACK;
