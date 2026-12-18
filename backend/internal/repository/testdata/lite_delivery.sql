BEGIN;
DO $$
DECLARE
 o bigint;
 rid bigint;
 old_rid bigint;
 request uuid:=gen_random_uuid();
 draft jsonb:='{"platform":"manual","source_id":"delivery-sample","shop":"测试商家","product":"account","quantity":6,"title":"分批交付","method":"wechat","currency":"CNY","unit_price":500}';
 receipt jsonb:='{"platform":"manual","merchant_order":"DEL-1","currency":"CNY","payment_state":"paid","quantity":6,"delivered":2,"confirm_delivery":true,"expected_check":null}';
 payment jsonb:='{"merchant_order":"DEL-1","payer":"personal","payee":"商家","operator_name":"本机","currency":"CNY","method":"wechat","amount":3000,"transaction_no":"PAY-DEL-1","quantity":6}';
 m jsonb;
BEGIN
 o:=lite_run_command(gen_random_uuid(),'order',draft,'purchase');
 receipt:=receipt||jsonb_build_object('order_id',o);
 PERFORM lite_run_command(request,'receipt',receipt,'purchase');
 PERFORM lite_run_command(request,'receipt',receipt,'purchase');
 PERFORM lite_run_command(gen_random_uuid(),'receipt',receipt,'purchase');
 SELECT id INTO STRICT rid FROM lite_receipts WHERE order_id=o;
 IF NOT EXISTS(SELECT FROM lite_delivery_checks WHERE receipt_id=rid AND state='waiting' AND target=2)
    OR EXISTS(SELECT FROM lite_cash WHERE order_id=o) OR EXISTS(SELECT FROM lite_units WHERE order_id=o)
    THEN RAISE EXCEPTION 'premature inventory or payment'; END IF;
 payment:=payment||jsonb_build_object('order_id',o,'receipt_id',rid,'expected_check',1);
 request:=gen_random_uuid();
 PERFORM lite_run_command(request,'pay',payment,'finance');
 PERFORM lite_run_command(request,'pay',payment,'finance');
 BEGIN
  PERFORM lite_run_command(gen_random_uuid(),'pay',payment,'finance');
  RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='new id paid twice';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 IF (SELECT count(*) FROM lite_cash WHERE order_id=o)<>1 OR
    (SELECT delivered FROM lite_order_summary WHERE id=o)<>2 OR
    (lite_book_details()->'delivery_checks'->rid::text->>'added')::int IS DISTINCT FROM 2
    THEN RAISE EXCEPTION 'confirmation was lost or paid twice'; END IF;
 old_rid:=rid;
 m:=jsonb_build_object('order_id',o,'expected_delivered',2,'expected_receipt',rid,'quantity',1,'labels',jsonb_build_array('保留此标识'));
 PERFORM lite_run_command(gen_random_uuid(),'deliver',m,'inventory');
 BEGIN
  PERFORM lite_run_command(gen_random_uuid(),'deliver',m,'inventory');
  RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='stale manual delivery';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 receipt:=receipt||jsonb_build_object('previous',rid,'expected_check',2,'delivered',4);
 PERFORM lite_run_command(gen_random_uuid(),'receipt',receipt,'purchase');
 PERFORM lite_run_command(gen_random_uuid(),'receipt',receipt,'purchase');
 SELECT max(id) INTO rid FROM lite_receipts WHERE order_id=o;
 IF NOT EXISTS(SELECT FROM lite_delivery_checks WHERE receipt_id=rid AND added=1 AND state='applied')
    OR (SELECT delivered FROM lite_order_summary WHERE id=o)<>4 OR
    NOT EXISTS(SELECT FROM lite_stock WHERE order_id=o AND label='保留此标识')
    THEN RAISE EXCEPTION 'manual units overwritten or double counted'; END IF;
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'receipt',receipt||'{"delivered":2}','purchase');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='stale receipt';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'deliver',m||'{"expected_delivered":4}','inventory');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='stale receipt in manual form';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 PERFORM lite_run_command(gen_random_uuid(),'replace',jsonb_build_object('order_id',o,'target',
    (SELECT min(id) FROM lite_stock WHERE order_id=o AND state='ready')),'inventory');
 receipt:=receipt||jsonb_build_object('previous',rid,'delivered',6);
 PERFORM lite_run_command(gen_random_uuid(),'receipt',receipt,'purchase');
 IF (SELECT delivered FROM lite_order_summary WHERE id=o)<>6
    OR (SELECT count(*) FROM lite_stock WHERE order_id=o AND state='ready')<>6
    OR (SELECT sum(added) FROM lite_delivery_checks WHERE order_id=o)<>5
    OR (SELECT count(*) FROM lite_activity WHERE order_id=o AND step='delivery_check' AND info->>'after'='applied')<>3
    THEN RAISE EXCEPTION 'replacement counted as original or missing audit'; END IF;

 -- Saving a paid page by itself never authorizes delivery. A later edit
 -- invalidates an earlier confirmation. An old dialog cannot reinstate it.
 o:=lite_run_command(gen_random_uuid(),'order',draft||'{"product":"phone"}','purchase');
 receipt:=(receipt-'previous')||jsonb_build_object('order_id',o,'merchant_order','DEL-2','delivered',1,'expected_check',null);
 PERFORM lite_run_command(gen_random_uuid(),'receipt',receipt,'purchase');
 SELECT id INTO STRICT old_rid FROM lite_receipts WHERE order_id=o;
 receipt:=receipt||jsonb_build_object('previous',old_rid,'expected_check',1,'delivered',3,'confirm_delivery',false);
 PERFORM lite_run_command(gen_random_uuid(),'receipt',receipt,'purchase');
 SELECT max(id) INTO rid FROM lite_receipts WHERE order_id=o;
 IF NOT EXISTS(SELECT FROM lite_delivery_checks WHERE receipt_id=old_rid AND state='superseded') THEN RAISE EXCEPTION 'unverified edit retained permission'; END IF;
 receipt:=receipt||jsonb_build_object('previous',rid,'expected_check',null,'confirm_delivery',true);
 PERFORM lite_run_command(gen_random_uuid(),'receipt',receipt,'purchase');
 PERFORM lite_run_command(gen_random_uuid(),'receipt',receipt||'{"expected_check":1,"confirm_delivery":false}','purchase');
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'receipt',receipt,'purchase');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='stale approval after withdrawal';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 payment:=payment||jsonb_build_object('order_id',o,'receipt_id',rid,'merchant_order','DEL-2','transaction_no','PAY-DEL-2','expected_check',2);
 PERFORM lite_run_command(gen_random_uuid(),'pay',payment,'finance');
 IF (SELECT delivered FROM lite_order_summary WHERE id=o)<>0 THEN RAISE EXCEPTION 'delivery after withdrawal'; END IF;
 PERFORM lite_run_command(gen_random_uuid(),'receipt',receipt||'{"expected_check":2}','purchase');
 PERFORM lite_run_command(gen_random_uuid(),'refund',jsonb_build_object('order_id',o,'amount',3000,'transaction_no','REF-DEL-2'),'finance');
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'receipt',receipt||'{"expected_check":4,"delivered":6}','purchase');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='delivered after full refund';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 IF (SELECT delivered FROM lite_order_summary WHERE id=o)<>3 OR EXISTS(SELECT FROM lite_stock WHERE order_id=o AND state='ready')
   THEN RAISE EXCEPTION 'refund restored stock'; END IF;
 o:=lite_run_command(gen_random_uuid(),'order',draft,'purchase');
 PERFORM lite_run_command(gen_random_uuid(),'cancel',jsonb_build_object('order_id',o),'purchase');
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'receipt',jsonb_build_object('order_id',o,'platform','manual','currency','CNY','merchant_order','CANCELLED'),'purchase');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='accepted cancelled receipt';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 -- Payment without an existing receipt. A reported amount cannot replace
 -- a reconciled payment. No extra command is required after confirmation.
 o:=lite_run_command(gen_random_uuid(),'order',draft,'purchase');
 payment:=(payment-'receipt_id'-'expected_check')||jsonb_build_object('order_id',o,'merchant_order','DEL-3','transaction_no','PAY-DEL-3');
 PERFORM lite_run_command(gen_random_uuid(),'pay',payment,'finance');
 receipt:=(receipt-'previous')||jsonb_build_object('order_id',o,'merchant_order','DEL-3','delivered',2,'amount',3000);
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'receipt',receipt||'{"amount":3100}','purchase');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='accepted conflicting amount';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 PERFORM lite_run_command(gen_random_uuid(),'receipt',receipt,'purchase');
 IF (SELECT delivered FROM lite_order_summary WHERE id=o)<>2 THEN RAISE EXCEPTION 'receipt after payment'; END IF;
 RAISE NOTICE 'confirmed 2 -> 4 -> 6, payment first/last, approvals, withdrawal, replay, manual units, replacement, stale forms, cancellation and refund passed';
END;
$$;
ROLLBACK;
