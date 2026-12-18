BEGIN;
DO $$
DECLARE
 oid bigint; original bigint; adjustment bigint; claim_a bigint; claim_b bigint; manual jsonb;
 payload jsonb;
BEGIN
 oid:=lite_buy('order','{"platform":"manual","source_id":"test-expense","shop":"费用回放","product":"account","quantity":1,"title":"费用","method":"alipay","currency":"CNY"}');
 manual:=jsonb_build_object('order_id',oid,'at','2026-01-22 18:45+08','merchant_order','TEST-MONTH',
   'amount',5400,'transaction_no','TEST-TX','currency','CNY','payer','personal','payee','test','operator_name','test','voucher','invoice-01');
 PERFORM lite_run_command(gen_random_uuid(),'pay',manual,'finance');
 SELECT id INTO STRICT original FROM lite_cash WHERE order_id=oid;
 claim_a:=lite_run_command(gen_random_uuid(),'claim',jsonb_build_object('ids',jsonb_build_array(original)),'finance');
 PERFORM lite_run_command(gen_random_uuid(),'settle',jsonb_build_object('claim_id',claim_a),'finance');
 PERFORM lite_run_command(gen_random_uuid(),'refund',jsonb_build_object('order_id',oid,'at','2026-02-04 12:00+08',
     'transaction_no','REFUND-MONTH','amount',225,'voucher','invoice-02'),'finance');
 SELECT id INTO STRICT adjustment FROM lite_cash WHERE refund_of=original AND payer='personal' AND claim_id IS NULL;
 claim_b:=lite_run_command(gen_random_uuid(),'claim',jsonb_build_object('ids',jsonb_build_array(adjustment)),'finance');
 IF claim_a=claim_b OR NOT EXISTS(SELECT FROM lite_cash c JOIN lite_claims b ON b.id=c.claim_id WHERE c.id=original
     AND c.claim_id=claim_a AND b.settled_at IS NOT NULL AND c.amount=5400)
    OR (SELECT net FROM lite_order_summary WHERE id=oid)<>5175 THEN RAISE EXCEPTION 'rewrote historical claim'; END IF;
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'claim',jsonb_build_object('ids',jsonb_build_array(adjustment)),'finance');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='duplicate adjustment';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 PERFORM lite_run_command(gen_random_uuid(),'settle',jsonb_build_object('claim_id',claim_b),'finance');
 payload:=lite_book_details();
 IF NOT EXISTS(SELECT FROM jsonb_array_elements(payload->'cash') c WHERE c->>'id'=adjustment::text
    AND c->>'refund_of'=original::text AND c->>'claim_id'=claim_b::text AND c->>'settled_at' IS NOT NULL)
    THEN RAISE EXCEPTION 'missing adjustment data'; END IF;
 RAISE NOTICE 'payment 54.00, following month refund 2.25, independent claims, net 51.75 passed';
END;$$;
ROLLBACK;
