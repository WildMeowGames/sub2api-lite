-- Run in an isolated migrated database. All mutations roll back.
BEGIN;
DO $$
DECLARE
 p jsonb := jsonb_build_object('shop','Demo','product','account','currency','CNY','source_id','local-test','title','Test',
   'quantity',2,'amount',101,'platform','manual','fingerprints',jsonb_build_array(repeat('a',64),repeat('b',64)),
   'sealed',jsonb_build_array('sealedA','sealedB'),'at','1999-01-01');
 a bigint; b bigint; c bigint; f bigint; pay bigint; pay_b bigint; claim bigint; uid bigint; j bigint; h bigint;
 req uuid:=gen_random_uuid(); trash uuid:=gen_random_uuid(); stale uuid; purge uuid:=gen_random_uuid();
 data jsonb; books jsonb; task jsonb;
BEGIN
 a:=lite_record_purchase(req,p);
 ASSERT (SELECT paid_at=created_at AND paid_at=now() FROM lite_orders WHERE id=a);
 ASSERT (SELECT array_agg(cost ORDER BY ordinal) FROM lite_stock WHERE order_id=a)=ARRAY[51,50]::numeric[];
 SELECT id INTO STRICT uid FROM lite_stock WHERE order_id=a AND ordinal=1;
 SELECT id INTO STRICT pay FROM lite_cash WHERE order_id=a AND occurred_at=now();
 ASSERT lite_record_purchase(req,p)=a;
 BEGIN
   PERFORM lite_record_purchase(gen_random_uuid(),p||'{"sealed":[],"fingerprints":[]}');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='quantity-only entry allowed';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 b:=lite_record_purchase(gen_random_uuid(),p||jsonb_build_object('product','phone','with_order',a,'expected_members',1,
   'fingerprints',jsonb_build_array(repeat('c',64),repeat('d',64))));
 SELECT id INTO STRICT pay_b FROM lite_cash WHERE order_id=b;
 f:=lite_record_purchase(gen_random_uuid(),p||'{"product":"fee","quantity":1,"fingerprints":[],"sealed":[]}');
 PERFORM lite_buy('allocate',jsonb_build_object('order_id',f,'target',a,'amount',50));
 PERFORM lite_expense('voucher',jsonb_build_object('cash_id',pay,'voucher','demo'));
 PERFORM lite_expense('voucher',jsonb_build_object('cash_id',pay_b,'voucher','demo'));
 claim:=lite_expense('claim',jsonb_build_object('ids',jsonb_build_array(pay,pay_b)));
 INSERT INTO lite_vouchers(cash_id,mime,content) VALUES(pay,'image/png','data');
 PERFORM lite_inventory('reserve',jsonb_build_object('order_id',a,'quantity',1,'unit_id',uid));
 SELECT id INTO STRICT j FROM lite_authorizations WHERE unit_id=uid;
 h:=lite_entitlement('hold_phone',jsonb_build_object('job_id',j,'unit_id',(SELECT id FROM lite_units WHERE order_id=b AND ordinal=1)));
 data:=jsonb_build_object('order_id',a);
 BEGIN
   PERFORM lite_change_purchase(gen_random_uuid(),'purge_purchase',data);
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='direct purge allowed';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 ASSERT lite_change_purchase(trash,'delete_purchase',data)=a;
 ASSERT lite_change_purchase(trash,'delete_purchase',data)=a;
 books:=lite_book_details();
 ASSERT NOT EXISTS(SELECT FROM lite_orders WHERE id=a);
 ASSERT NOT EXISTS(SELECT FROM lite_stock WHERE order_id=a);
 ASSERT EXISTS(SELECT FROM lite_delivery_items WHERE unit_id=uid);
 ASSERT NOT (books->'delivery_units' ? uid::text);
 ASSERT jsonb_array_length(books->'deleted_orders')=1 AND jsonb_array_length(books->'orders')=2;
 ASSERT jsonb_array_length(books->'cash')=2 AND jsonb_array_length(books->'stock')=2;
 ASSERT books->'purchase_sets'='{}' AND books->'allocations'='[]' AND books->'jobs'='[]';
 BEGIN
   PERFORM lite_inventory('reserve',jsonb_build_object('order_id',a,'quantity',1));
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='deleted order could be reserved';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'skip',jsonb_build_object('job_id',j),'authorization');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='hidden job could be changed';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'voucher',jsonb_build_object('cash_id',pay,'voucher','changed'),'finance');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='hidden payment could be changed';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 ASSERT (SELECT voucher='demo' FROM lite_cash WHERE id=pay);
 ASSERT (SELECT status='waiting' FROM lite_authorizations WHERE id=j);
 c:=lite_record_purchase(gen_random_uuid(),p||jsonb_build_object('with_order',b,'expected_members',1,
    'fingerprints',jsonb_build_array(repeat('e',64),repeat('f',64))));
 ASSERT (lite_book_details()->'purchase_sets'->>c::text)::bigint=b;
 ASSERT lite_change_purchase(gen_random_uuid(),'restore_purchase',data||jsonb_build_object('deletion_id',trash))=a;
 ASSERT (SELECT id=uid AND state='reserved' FROM lite_stock WHERE order_id=a AND ordinal=1);
 ASSERT (lite_book_details()->'purchase_sets'->>c::text)::bigint=a;
 ASSERT EXISTS(SELECT FROM lite_cash WHERE id=pay AND claim_id=claim);
 ASSERT (lite_book_details()->'delivery_units' ? uid::text);
 stale:=trash;
 trash:=gen_random_uuid();
 PERFORM lite_change_purchase(trash,'delete_purchase',data);
 BEGIN
   PERFORM lite_change_purchase(gen_random_uuid(),'purge_purchase',data||jsonb_build_object('deletion_id',stale));
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='stale purge allowed';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 data:=data||jsonb_build_object('deletion_id',trash);
 ASSERT lite_change_purchase(purge,'purge_purchase',data)=a;
 ASSERT lite_change_purchase(purge,'purge_purchase',data)=a;
 ASSERT NOT EXISTS(SELECT FROM lite_order_records WHERE id=a);
 ASSERT NOT EXISTS(SELECT FROM lite_purchase_trash WHERE order_id=a);
 ASSERT NOT EXISTS(SELECT FROM lite_delivery_items WHERE unit_id=uid);
 ASSERT NOT EXISTS(SELECT FROM lite_cash WHERE id=pay);
 ASSERT NOT EXISTS(SELECT FROM lite_allocations WHERE target_order=a);
 ASSERT EXISTS(SELECT FROM lite_claims WHERE id=claim);
 ASSERT NOT EXISTS(SELECT FROM lite_entitlements WHERE id=h);
 ASSERT NOT EXISTS(SELECT FROM lite_authorizations WHERE id=j);
 ASSERT (SELECT state='ready' FROM lite_stock WHERE order_id=b AND ordinal=1);
 ASSERT (lite_book_details()->'purchase_sets'->>c::text)::bigint=b;
 ASSERT lite_record_purchase(gen_random_uuid(),p)<>a;
 PERFORM lite_inventory('reserve',jsonb_build_object('order_id',c,'quantity',1));
 SELECT id INTO STRICT j FROM lite_authorizations WHERE unit_id IN (SELECT id FROM lite_units WHERE order_id=c);
 h:=lite_entitlement('hold_phone',jsonb_build_object('job_id',j,'unit_id',(SELECT id FROM lite_units WHERE order_id=b AND ordinal=1)));
 task:=jsonb_build_object('job_id',j,'hold_id',h);
 PERFORM lite_entitlement('uncertain_phone',task);
 trash:=gen_random_uuid();
 PERFORM lite_change_purchase(trash,'delete_purchase',jsonb_build_object('order_id',c));
 PERFORM lite_change_purchase(gen_random_uuid(),'purge_purchase',jsonb_build_object('order_id',c,'deletion_id',trash));
 ASSERT (SELECT state='uncertain' FROM lite_entitlements WHERE id=h);
 PERFORM lite_entitlement('spent_phone',task||'{"delivery_result":"received"}'::jsonb);
 ASSERT (SELECT state='used' FROM lite_entitlements WHERE id=h);
 trash:=gen_random_uuid();
 PERFORM lite_change_purchase(trash,'delete_purchase',jsonb_build_object('order_id',b));
 PERFORM lite_change_purchase(gen_random_uuid(),'purge_purchase',jsonb_build_object('order_id',b,'deletion_id',trash));
 ASSERT NOT EXISTS(SELECT FROM lite_authorizations WHERE id=j);
 ASSERT NOT EXISTS(SELECT FROM lite_claims WHERE id=claim);
 ASSERT NOT EXISTS(SELECT FROM lite_purchase_sets);
 ASSERT NOT EXISTS(SELECT FROM lite_entitlements WHERE id=h);
 RAISE NOTICE 'purchase, conceal, restore, purge, cross-order billing and replay checks passed';
END;
$$;
ROLLBACK;
