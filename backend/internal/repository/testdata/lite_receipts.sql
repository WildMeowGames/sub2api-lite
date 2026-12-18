BEGIN;
DO $$
DECLARE
 o bigint; phone bigint; j bigint; h bigint; aid bigint; next_job bigint; rid bigint;
 charged bigint; review bigint; observed jsonb; original_used timestamptz;
 req uuid:=gen_random_uuid();
 draft jsonb:='{"platform":"manual","source_id":"receipt-demo","shop":"测试商家","product":"account","quantity":5,"title":"测试采购","method":"wechat","currency":"CNY","unit_price":500}';
 receipt jsonb:='{"platform":"manual","merchant_order":"demo-A","currency":"CNY","payment_state":"pending","page_amount":1650}';
 pay jsonb:='{"merchant_order":"demo-A","payer":"personal","payee":"测试商家","operator_name":"经办人","currency":"CNY","method":"alipay","amount":1600,"transaction_no":"test-trade","quantity":4}';
BEGIN
 o:=lite_command(gen_random_uuid(),'order',draft);
 receipt:=receipt||jsonb_build_object('order_id',o);
 PERFORM lite_command(req,'receipt',receipt);
 PERFORM lite_command(req,'receipt',receipt);
 PERFORM lite_command(gen_random_uuid(),'receipt',receipt);
 IF (SELECT count(*) FROM lite_receipts WHERE order_id=o)<>1
     OR NOT EXISTS(SELECT FROM lite_receipts WHERE order_id=o AND amount IS NULL AND page_amount=1650)
     OR EXISTS(SELECT FROM lite_cash WHERE order_id=o)
     OR EXISTS(SELECT FROM lite_units WHERE order_id=o) THEN RAISE EXCEPTION 'duplicate or premature payment'; END IF;
 SELECT max(id) INTO rid FROM lite_receipts WHERE order_id=o;
 receipt:=receipt||jsonb_build_object('previous',rid,'payment_state','paid','amount',1600,'quantity',4,'delivered',2,'method','alipay','transaction_no','test-trade');
 PERFORM lite_command(gen_random_uuid(),'receipt',receipt);
 SELECT max(id) INTO rid FROM lite_receipts WHERE order_id=o;
 BEGIN
   PERFORM lite_command(gen_random_uuid(),'receipt',receipt||jsonb_build_object('previous',rid,'payment_state','pending'));
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='accepted stale callback';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 BEGIN
   PERFORM lite_command(gen_random_uuid(),'receipt',receipt||jsonb_build_object('previous',rid,'merchant_order','other'));
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='accepted unrelated receipt';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 pay:=pay||jsonb_build_object('order_id',o,'receipt_id',rid);
 BEGIN
   PERFORM lite_command(gen_random_uuid(),'pay',pay);
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='accepted unconfirmed variance';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 pay:=pay||'{"accept_changes":true,"confirm_delivery":true}';
 req:=gen_random_uuid();
 PERFORM lite_command(req,'pay',pay);
 PERFORM lite_command(req,'pay',pay);
 IF (SELECT count(*) FROM lite_cash WHERE order_id=o)<>1 OR (SELECT count(*) FROM lite_units WHERE order_id=o)<>4
   OR NOT EXISTS(SELECT FROM lite_checkout_changes WHERE order_id=o AND quoted_quantity=5 AND preferred_method='wechat')
   OR (SELECT count(*) FROM lite_stock WHERE order_id=o AND state='ready')<>2 THEN RAISE EXCEPTION 'reconciliation'; END IF;
 IF NOT EXISTS(SELECT FROM lite_order_summary WHERE id=o AND status='partial' AND delivered=2 AND quantity=4)
   THEN RAISE EXCEPTION 'partial shipment'; END IF;
 IF NOT EXISTS(SELECT FROM jsonb_array_elements(lite_book_details()->'receipts') r
      WHERE (r->>'id')::bigint=rid AND (r->>'page_amount')::bigint=1650 AND (r->>'amount')::bigint=1600)
      OR NOT EXISTS(SELECT FROM lite_cash WHERE order_id=o AND amount=1600) THEN
    RAISE EXCEPTION 'order total mixed with cash'; END IF;
 phone:=lite_command(gen_random_uuid(),'order',draft||'{"product":"phone","quantity":3}');
 PERFORM lite_command(gen_random_uuid(),'pay',(pay-'receipt_id'-'confirm_delivery')||jsonb_build_object('order_id',phone,'merchant_order','demo-B','transaction_no','phone-trade','method','wechat','quantity',3,'amount',1500));
 PERFORM lite_buy('deliver',jsonb_build_object('order_id',phone,'quantity',3));
 PERFORM lite_inventory('reserve',jsonb_build_object('order_id',o,'quantity',2));
 SELECT min(a.id),max(a.id) INTO j,next_job FROM lite_authorizations a JOIN lite_units u ON a.unit_id=u.id WHERE u.order_id=o;
 h:=lite_command(gen_random_uuid(),'hold_phone',jsonb_build_object('job_id',j));
 BEGIN
   PERFORM lite_command(gen_random_uuid(),'hold_phone',jsonb_build_object('job_id',next_job,'unit_id',(SELECT unit_id FROM lite_entitlements WHERE id=h)));
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='same unit allocated twice';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 PERFORM lite_run_command(gen_random_uuid(),'uncertain_phone',jsonb_build_object('job_id',j,'hold_id',h,
    'review_reason','network','delivery_result','unknown','service_ref','TEST-REF'),'inventory');
 PERFORM lite_run_command(gen_random_uuid(),'uncertain_phone',jsonb_build_object('job_id',j,'hold_id',h,
    'review_reason','timeout','delivery_result','missing'),'inventory');
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'release_phone',jsonb_build_object('job_id',j,'hold_id',h,'previous_review',NULL),'inventory');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='stale phone review released pending stock';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 IF (SELECT count(*) FROM lite_phone_reviews WHERE hold_id=h AND service_ref='TEST-REF')<>2 THEN
   RAISE EXCEPTION 'lost phone observations'; END IF;
 PERFORM lite_command(gen_random_uuid(),'skip',jsonb_build_object('job_id',j));
 IF (SELECT state FROM lite_entitlements WHERE id=h)<>'uncertain' THEN RAISE EXCEPTION 'unknown charge released'; END IF;
 PERFORM lite_command(gen_random_uuid(),'release_phone',jsonb_build_object('job_id',j,'hold_id',h));
 h:=lite_command(gen_random_uuid(),'hold_phone',jsonb_build_object('job_id',next_job,
      'unit_id',(SELECT min(id) FROM lite_stock WHERE order_id=phone AND state='ready')));
 req:=gen_random_uuid();
 PERFORM lite_run_command(req,'spent_phone',jsonb_build_object('job_id',next_job,'hold_id',h,
    'delivery_result','missing','review_reason','no_delivery','service_ref','TEST-REF'),'inventory');
 PERFORM lite_run_command(req,'spent_phone',jsonb_build_object('job_id',next_job,'hold_id',h,
    'delivery_result','missing','review_reason','no_delivery','service_ref','TEST-REF'),'inventory');
 IF (SELECT count(*) FROM lite_phone_reviews WHERE hold_id=h AND billing='used' AND delivery='missing')<>1 OR
    NOT EXISTS(SELECT FROM lite_activity WHERE trace_id=req::text AND step='phone_review' AND outcome='attention' AND info->>'billing'='used')
    THEN RAISE EXCEPTION 'missing charge anomaly'; END IF;
 charged:=h;
 SELECT max(id) INTO review FROM lite_phone_reviews WHERE hold_id=h;
 SELECT used_at INTO original_used FROM lite_units WHERE id=(SELECT unit_id FROM lite_entitlements WHERE id=h);
 h:=lite_command(gen_random_uuid(),'hold_phone',jsonb_build_object('job_id',next_job));
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'spent_phone',jsonb_build_object('job_id',next_job,'hold_id',h,'service_ref','TEST-REF'),'inventory');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='duplicate service charge';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 IF (SELECT state FROM lite_entitlements WHERE id=h)<>'reserved' THEN RAISE EXCEPTION 'duplicate charge changed hold'; END IF;
 INSERT INTO accounts(name,platform,type,credentials) VALUES('receipt-demo','openai','oauth','{"chatgpt_account_id":"demo"}') RETURNING id INTO aid;
 PERFORM lite_command(gen_random_uuid(),'bind',jsonb_build_object('job_id',next_job,'account_id',aid));
 observed:=jsonb_build_object('job_id',next_job,'hold_id',charged,'previous_review',review,'delivery_result','received');
 req:=gen_random_uuid();
 PERFORM lite_run_command(req,'review_phone',observed,'inventory');
 PERFORM lite_run_command(req,'review_phone',observed,'inventory');
 IF (SELECT count(*) FROM lite_phone_reviews WHERE hold_id=charged)<>2
   OR (SELECT count(*) FROM lite_phone_charge_refs WHERE hold_id=charged)<>1
   OR NOT EXISTS(SELECT FROM lite_activity WHERE trace_id=req::text AND step='phone_review' AND outcome='ok'
                AND info->>'previous_delivery'='missing' AND info->>'delivery_result'='received' AND account_id=aid)
   OR original_used IS DISTINCT FROM (SELECT used_at FROM lite_units WHERE id=(SELECT unit_id FROM lite_entitlements WHERE id=charged))
   THEN RAISE EXCEPTION 'late delivery changed charge or lost history'; END IF;
 BEGIN
   PERFORM lite_command(gen_random_uuid(),'review_phone',observed);
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='accepted stale follow-up';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 SELECT max(id) INTO review FROM lite_phone_reviews WHERE hold_id=charged;
 observed:=observed||jsonb_build_object('previous_review',review);
 PERFORM lite_command(gen_random_uuid(),'review_phone',observed);
 IF (SELECT count(*) FROM lite_phone_reviews WHERE hold_id=charged)<>2 THEN RAISE EXCEPTION 'duplicate follow-up'; END IF;
 BEGIN
   PERFORM lite_command(gen_random_uuid(),'review_phone',observed||'{"service_ref":"OTHER"}');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='replaced a reconciled service reference';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 BEGIN
   PERFORM lite_command(gen_random_uuid(),'review_phone',observed||'{"delivery_result":"missing"}');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='late callback reversed confirmed delivery';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 IF (SELECT count(*) FROM lite_stock WHERE order_id=phone AND state='ready')<>2
    OR (SELECT count(*) FROM lite_stock WHERE order_id=phone AND state='used' AND account_id=aid)<>1
    OR (SELECT sum(amount) FROM lite_cash WHERE order_id IN (o,phone))<>3100
    OR jsonb_array_length(lite_book_details()->'holds')<3 THEN RAISE EXCEPTION 'consumption, release or cost'; END IF;
 RAISE NOTICE 'receipt replay, price and quantity change, partial delivery, conflicting reservations, charge review and consumption passed';
END;
$$;
ROLLBACK;
