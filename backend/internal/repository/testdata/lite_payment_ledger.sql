-- Run against an isolated migrated database. History does not imply inventory.
BEGIN;
DO $$
DECLARE
 mid bigint;
 oid bigint;
 cid bigint;
 deletion uuid;
 payload jsonb;
 books jsonb;
 obsolete text;
 prior jsonb:=lite_book_details();
 chosen_time timestamptz:='2025-01-03 14:15:16+08';
BEGIN
 INSERT INTO lite_merchants(platform,external_id,name) VALUES('manual','ledger-history-test','Demo') RETURNING id INTO mid;
 INSERT INTO lite_order_records(merchant_id,shop,product,title,url,currency,quantity,method,created_at,merchant_order)
 VALUES(mid,'Demo','account','Historical order','','CNY',3,'other',chosen_time,'history-test') RETURNING id INTO oid;
 INSERT INTO lite_cash(order_id,amount,method,occurred_at,manual_entry)
 VALUES(oid,101,'other',chosen_time,true) RETURNING id INTO cid;
 ASSERT (SELECT status='recorded' AND paid=101 AND paid_at IS NULL AND created_at=chosen_time AND delivered=0
   FROM lite_order_summary WHERE id=oid);
 books:=lite_book_details();
 ASSERT books->'stock'=prior->'stock' AND books->'jobs'=prior->'jobs' AND books->'accounts'=prior->'accounts';
 ASSERT jsonb_array_length(books->'cash')=jsonb_array_length(prior->'cash')+1;
 ASSERT jsonb_array_length(books->'orders')=jsonb_array_length(prior->'orders')+1;
 ASSERT NOT EXISTS(SELECT FROM jsonb_array_elements(books->'cash') AS entry
   WHERE entry ?| ARRAY['claim_id','payer','payee','project','operator_name','files','voucher','issued_at','settled_at']);
 FOREACH obsolete IN ARRAY ARRAY['refund','claim','settle','voucher','allocate'] LOOP
   BEGIN
     PERFORM lite_run_command(gen_random_uuid(),obsolete,jsonb_build_object('order_id',oid,'amount',1),'finance');
     RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='obsolete command accepted';
   EXCEPTION WHEN raise_exception THEN ASSERT SQLERRM='未知操作'; END;
 END LOOP;
 PERFORM lite_run_command(gen_random_uuid(),'correct',jsonb_build_object('cash_id',cid,'amount',102,'previous',101),'finance');
 ASSERT (SELECT paid=102 AND status='recorded' FROM lite_order_summary WHERE id=oid);
 ASSERT (SELECT count(*) FROM lite_amount_changes WHERE cash_id=cid AND prior_amount=101 AND new_amount=102)=1;
 payload:=jsonb_build_object('order_id',oid);
 PERFORM lite_change_purchase(gen_random_uuid(),'delete_purchase',payload);
 SELECT deletion_id INTO STRICT deletion FROM lite_purchase_trash WHERE order_id=oid;
 books:=lite_book_details();
 ASSERT books->'orders'=prior->'orders' AND books->'cash'=prior->'cash';
 ASSERT jsonb_array_length(books->'deleted_orders')=jsonb_array_length(prior->'deleted_orders')+1;
 PERFORM lite_change_purchase(gen_random_uuid(),'restore_purchase',payload||jsonb_build_object('deletion_id',deletion));
 ASSERT (SELECT status='recorded' AND paid=102 FROM lite_order_summary WHERE id=oid);
 ASSERT (SELECT occurred_at=chosen_time FROM lite_cash WHERE order_id=oid);
 ASSERT lite_book_details()->'deleted_orders'=prior->'deleted_orders';
 PERFORM lite_change_purchase(gen_random_uuid(),'delete_purchase',payload);
 SELECT deletion_id INTO STRICT deletion FROM lite_purchase_trash WHERE order_id=oid;
 PERFORM lite_change_purchase(gen_random_uuid(),'purge_purchase',payload||jsonb_build_object('deletion_id',deletion));
 ASSERT NOT EXISTS(SELECT FROM lite_order_records WHERE id=oid);
 ASSERT NOT EXISTS(SELECT FROM lite_amount_changes WHERE cash_id=cid);
 ASSERT NOT EXISTS(SELECT FROM lite_cash WHERE id=cid);
 ASSERT lite_book_details()=prior;
 RAISE NOTICE 'Historical purchase, time, payment correction, removal and recovery checks passed';
END;
$$;
ROLLBACK;
