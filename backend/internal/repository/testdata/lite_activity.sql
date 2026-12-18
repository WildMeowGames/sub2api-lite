-- Uses only synthetic identifiers. No provider connection or real charge.
BEGIN;
DO $$
DECLARE
 oid bigint; rid bigint; jid bigint; aid bigint; cid bigint;
 request_id uuid:=gen_random_uuid();
 quote_id uuid:=gen_random_uuid();
 pay_id uuid:=gen_random_uuid();
 reserve_id uuid:=gen_random_uuid();
 test_ref text:=gen_random_uuid()::text;
 cmd jsonb; details jsonb;
BEGIN
 INSERT INTO lite_activity(trace_id,scope,step,outcome) VALUES(quote_id::text,'market','quote_total','ok');
 cmd:=jsonb_build_object('shop','示例','source_id',test_ref,'platform','manual','title','demo-sensitive-title',
   'currency','CNY','product','account','quantity',3,'unit_price',670,'method','wechat',
   'lookup_trace',quote_id,'store_price',650,'store_estimate','{"fee":"0.59","buyer_fee":true,"total":2009}'::jsonb);
 oid:=lite_run_command(request_id,'order',cmd,'purchase');
 IF oid<>lite_run_command(request_id,'order',cmd-'store_estimate','purchase') THEN RAISE EXCEPTION 'different order'; END IF;
 IF NOT EXISTS(SELECT FROM lite_activity WHERE trace_id=request_id::text AND outcome='replay') THEN
    RAISE EXCEPTION 'missing replay'; END IF;
 IF NOT EXISTS(SELECT FROM lite_order_quotes WHERE order_id=oid AND store_price=650 AND fee=0.59 AND total=2009)
   THEN RAISE EXCEPTION 'quote mismatch'; END IF;
 cmd:=jsonb_build_object('order_id',oid,'merchant_order',test_ref,'transaction_no',test_ref,
   'currency','CNY','platform','manual','method','wechat','payment_state','paid','quantity',3,'delivered',2,
   'amount',2009,'payment_fee','0.59');
 PERFORM lite_run_command(gen_random_uuid(),'receipt',cmd,'purchase');
 SELECT id INTO rid FROM lite_receipts WHERE order_id=oid;
 IF rid IS NULL OR EXISTS(SELECT FROM lite_cash WHERE order_id=oid) THEN RAISE EXCEPTION 'receipt created payment'; END IF;
 cmd:=cmd||jsonb_build_object('receipt_id',rid,'payer','personal','payee','示例','operator_name','test',
    'confirm_delivery',true,'voucher','demo-sensitive-voucher');
 PERFORM lite_run_command(pay_id,'pay',cmd,'finance');
 PERFORM lite_run_command(pay_id,'pay',cmd,'finance');
 IF (SELECT count(*) FROM lite_cash WHERE order_id=oid)<>1 OR
    NOT EXISTS(SELECT FROM lite_cash WHERE order_id=oid AND payment_fee=0.59 AND amount=2009)
    OR (SELECT sum(cost) FROM lite_stock WHERE order_id=oid)<>2009
    OR (SELECT count(*) FROM lite_stock WHERE order_id=oid AND state='ready')<>2 THEN
    RAISE EXCEPTION 'incorrect fee, payment or delivery'; END IF;
 SELECT id INTO cid FROM lite_cash WHERE order_id=oid;
 PERFORM lite_run_command(gen_random_uuid(),'claim',jsonb_build_object('ids',jsonb_build_array(cid)),'finance');
 -- Partial refunds are independent rows. Never copy the original fee onto them.
 cmd:=jsonb_build_object('order_id',oid,'transaction_no','refund-'||test_ref,'amount',100);
 PERFORM lite_run_command(gen_random_uuid(),'refund',cmd,'finance');
 IF NOT EXISTS(SELECT FROM lite_cash WHERE refund_of=cid AND amount=100 AND payment_fee IS NULL)
    OR NOT EXISTS(SELECT FROM lite_activity WHERE order_id=oid AND step='refund_posted' AND info->>'refund_of'=cid::text)
    OR (SELECT net FROM lite_order_summary WHERE id=oid)<>1909 THEN RAISE EXCEPTION 'refund mismatch'; END IF;
 BEGIN
   UPDATE lite_cash SET payment_fee=0.01 WHERE refund_of=cid;
   RAISE EXCEPTION 'refund should not carry payment fee';
 EXCEPTION WHEN check_violation THEN NULL;
 END;
 PERFORM lite_run_command(reserve_id,'reserve',jsonb_build_object('order_id',oid,'quantity',1),'authorization');
 SELECT id INTO jid FROM lite_authorizations WHERE unit_id IN (SELECT id FROM lite_units WHERE order_id=oid);
 IF NOT EXISTS(SELECT FROM lite_activity WHERE trace_id=reserve_id::text AND step='job_state' AND job_id=jid)
    THEN RAISE EXCEPTION 'authorization not correlated'; END IF;
 INSERT INTO accounts(name,platform,type,credentials) VALUES('demo-sensitive-name','openai','oauth',
   '{"access_token":"demo-sensitive-token","chatgpt_account_id":"demo"}') RETURNING id INTO aid;
 PERFORM lite_run_command(gen_random_uuid(),'bind',jsonb_build_object('job_id',jid,'account_id',aid),'inventory');
 PERFORM set_config('lite.trace_id','',true);
 UPDATE accounts SET audio_check='{"automatic":true,"verdict":"degraded","reason":"audio_unsupported"}',schedulable=false WHERE id=aid;
 IF (SELECT count(DISTINCT trace_id) FROM lite_activity_feed WHERE account_id=aid AND step IN ('check','schedule'))<>1
    OR NOT EXISTS(SELECT FROM lite_activity_feed WHERE step='check' AND account_id=aid AND outcome='attention') THEN
    RAISE EXCEPTION 'account event missing'; END IF;
 SELECT lite_book_details() INTO details;
 IF (details->'quotes'->oid::text->>'total')::int<>2009 OR NOT EXISTS(
    SELECT FROM jsonb_array_elements(details->'cash') c WHERE (c->>'order_id')::bigint=oid AND (c->>'payment_fee')::numeric=0.59)
    THEN RAISE EXCEPTION 'missing fee in book payload'; END IF;
 IF EXISTS(SELECT FROM lite_activity_feed e WHERE (e.order_id=oid OR e.account_id=aid OR e.job_id=jid)
    AND (to_jsonb(e)::text LIKE '%demo-sensitive-%' OR to_jsonb(e)::text LIKE '%'||test_ref||'%'))
    THEN RAISE EXCEPTION 'unexpected raw field in logs'; END IF;
 RAISE NOTICE 'quoted 2009, cost 2009 incl fee 0.59, one payment, two delivered, linked authorization, trace redaction passed';
END;
$$;
ROLLBACK;
