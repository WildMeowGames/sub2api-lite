BEGIN;
DO $$
DECLARE
 draft jsonb:='{"platform":"manual","source_id":"less","shop":"测试","product":"account","quantity":3,"title":"数量确认","method":"wechat","currency":"CNY"}';
 tx jsonb:='{"transaction_no":"SHORT-A","merchant_order":"SHORT-O","amount":1998,"currency":"CNY","payer":"personal","payee":"test","operator_name":"tester"}';
 o bigint; t bigint; h bigint; j bigint; u bigint; r bigint; p jsonb; bad jsonb; req uuid:=gen_random_uuid();
BEGIN
 o:=lite_buy('order',draft);
 PERFORM lite_buy('pay',tx||jsonb_build_object('order_id',o));
 PERFORM lite_buy('deliver',jsonb_build_object('order_id',o,'quantity',2,'labels',jsonb_build_array('A','B')));
 PERFORM lite_buy('refund',jsonb_build_object('order_id',o,'amount',666,'transaction_no','SHORT-R'));
 IF (SELECT count(*) FROM lite_stock WHERE order_id=o AND state='pending')<>1 THEN RAISE EXCEPTION 'assumed a shortage'; END IF;
 p:=jsonb_build_object('order_id',o,'quantity',1,'previous_revision',0,'expected_delivered',2,'expected_refunded',666,'confirmed',true);
 FOREACH bad IN ARRAY ARRAY['{"quantity":2}'::jsonb,'{"quantity":-1}','{"expected_delivered":1}','{"expected_refunded":1}',
    '{"expected_receipt":2}','{"previous_revision":1}','{"confirmed":false}'] LOOP
   BEGIN
     PERFORM lite_run_command(gen_random_uuid(),'review_delivery',p||bad,'inventory');
     RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='invalid or stale adjustment accepted';
   EXCEPTION WHEN raise_exception THEN NULL; END;
 END LOOP;
 PERFORM lite_run_command(req,'review_delivery',p,'inventory');
 PERFORM lite_run_command(req,'review_delivery',p,'inventory');
 IF NOT EXISTS(SELECT FROM lite_order_summary WHERE id=o AND quantity=3 AND delivered=2 AND status='delivery_closed' AND net=1332 AND cancelled_delivery=1)
   OR (SELECT count(*) FROM lite_stock WHERE order_id=o AND state='ready' AND label IN ('A','B') AND cost=666)<>2
   OR (SELECT count(*) FROM lite_stock WHERE order_id=o AND state='returned' AND cost=0 AND delivered_at IS NULL)<>1
   OR (SELECT count(*) FROM lite_activity WHERE order_id=o AND step='delivery_adjustment')<>1
   OR (SELECT count(*) FROM lite_cash WHERE order_id=o)<>2 THEN RAISE EXCEPTION 'partial refund reconciliation'; END IF;
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'review_delivery',p||'{"quantity":0}','inventory');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='stale window reopened a shortage';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 BEGIN
   PERFORM lite_command(gen_random_uuid(),'deliver',jsonb_build_object('order_id',o,'quantity',1));
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='delivery into closed stock';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 PERFORM lite_command(gen_random_uuid(),'review_delivery',p||'{"previous_revision":1,"quantity":0}');
 IF NOT EXISTS(SELECT FROM lite_order_summary WHERE id=o AND status='partial' AND delivery_revision=2)
   OR NOT EXISTS(SELECT FROM lite_stock WHERE order_id=o AND ordinal=3 AND state='pending' AND cost=444)
 THEN RAISE EXCEPTION 'reopening entered inventory or failed to distribute'; END IF;
 BEGIN
   PERFORM lite_command(gen_random_uuid(),'deliver',jsonb_build_object('order_id',o,'quantity',1,'expected_delivery_revision',0));
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='old delivery form accepted';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 PERFORM lite_inventory('reserve',jsonb_build_object('order_id',o,'quantity',1));
 SELECT id INTO STRICT j FROM lite_authorizations WHERE unit_id IN (SELECT id FROM lite_units WHERE order_id=o);
 t:=lite_buy('order',draft||'{"product":"phone"}');
 PERFORM lite_buy('pay',tx||jsonb_build_object('order_id',t,'transaction_no','SHORT-B','merchant_order','SHORT-P','amount',1000));
 PERFORM lite_buy('refund',jsonb_build_object('order_id',t,'amount',1,'transaction_no','SHORT-D'));
 p:=jsonb_build_object('order_id',t,'quantity',3,'previous_revision',0,'expected_delivered',0,'expected_refunded',1,'confirmed',true);
 PERFORM lite_command(gen_random_uuid(),'review_delivery',p);
 IF NOT EXISTS(SELECT FROM lite_order_summary WHERE id=t AND status='delivery_closed' AND net=999 AND quantity=3 AND delivered=0)
   OR EXISTS(SELECT FROM lite_stock WHERE order_id=t AND (state<>'returned' OR cost<>0)) THEN RAISE EXCEPTION 'all unshipped with fee'; END IF;
 PERFORM lite_command(gen_random_uuid(),'review_delivery',p||'{"quantity":0,"previous_revision":1}');
 PERFORM lite_buy('deliver',jsonb_build_object('order_id',t,'quantity',1));
 SELECT id INTO STRICT u FROM lite_units WHERE order_id=t AND ordinal=1;
 h:=lite_entitlement('hold_phone',jsonb_build_object('job_id',j,'unit_id',u));
 PERFORM lite_entitlement('spent_phone',jsonb_build_object('job_id',j,'hold_id',h,'delivery_result','missing'));
 SELECT id INTO STRICT r FROM lite_phone_reviews WHERE hold_id=h;
 PERFORM lite_buy('refund',jsonb_build_object('order_id',t,'job_id',j,'hold_id',h,'unit_id',u,'previous_review',r,
    'expected_refunded',1,'transaction_no','SHORT-H','at',clock_timestamp(),'amount',333));
 p:=p||'{"previous_revision":2,"quantity":1,"expected_delivered":1,"expected_refunded":334}';
 PERFORM lite_command(gen_random_uuid(),'review_delivery',p);
 IF (SELECT array_agg(cost ORDER BY ordinal) FROM lite_stock WHERE order_id=t) IS DISTINCT FROM ARRAY[0,666,0]::numeric[]
 THEN RAISE EXCEPTION 'directed refund lost'; END IF;
 PERFORM lite_buy('refund',jsonb_build_object('order_id',t,'amount',333,'transaction_no','SHORT-G'));
 IF (SELECT array_agg(cost ORDER BY ordinal) FROM lite_stock WHERE order_id=t) IS DISTINCT FROM ARRAY[0,333,0]::numeric[]
 THEN RAISE EXCEPTION 'order credit spread to charged or returned shares'; END IF;
 PERFORM lite_command(gen_random_uuid(),'review_delivery',p||'{"previous_revision":3,"quantity":0,"expected_refunded":667}');
 IF (SELECT array_agg(cost ORDER BY ordinal) FROM lite_stock WHERE order_id=t) IS DISTINCT FROM ARRAY[0,167,166]::numeric[]
 THEN RAISE EXCEPTION 'rounding while reopening'; END IF;
 PERFORM lite_buy('refund',jsonb_build_object('order_id',t,'amount',333,'transaction_no','SHORT-REST'));
 IF (SELECT sum(cost) FROM lite_stock WHERE order_id=t)<>0 OR EXISTS(SELECT FROM lite_stock WHERE order_id=t AND state='ready')
 THEN RAISE EXCEPTION 'full refund'; END IF;
 RAISE NOTICE 'partial refunds, price-only, stale forms, reopening, directed service refunds and residual costs passed';
END;$$;
ROLLBACK;
