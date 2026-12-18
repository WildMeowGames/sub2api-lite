BEGIN;
DO $$
DECLARE
 a bigint; b bigint; c bigint; d bigint; j bigint; aid bigint; sid bigint;
 r uuid:=gen_random_uuid();
 p jsonb:='{"platform":"manual","source_id":"a","shop":"甲店","product":"account","quantity":10,"title":"授权","method":"wechat","currency":"CNY","unit_price":540}';
 tx jsonb:='{"payer":"personal","payee":"甲店","operator_name":"经办人","currency":"CNY","amount":5400,"voucher":"甲","merchant_order":"a1","transaction_no":"t1"}';
 v jsonb;
BEGIN
 a:=lite_command(r,'order',p);
 IF a<>lite_command(r,'order',p) THEN RAISE EXCEPTION 'duplicate request'; END IF;
 b:=lite_buy('order',p||'{"source_id":"b","shop":"乙店","quantity":6,"method":"alipay"}');
 c:=lite_buy('order',p||'{"source_id":"c","shop":"服务","quantity":1,"product":"fee"}');
 d:=lite_buy('order',p||'{"source_id":"d","shop":"接码","quantity":6,"product":"phone"}');
 PERFORM lite_buy('pay',tx||jsonb_build_object('order_id',a));
 PERFORM lite_buy('deliver',jsonb_build_object('order_id',a,'quantity',10));
 IF (SELECT count(*) FROM lite_stock WHERE state='ready')<>10 OR EXISTS(SELECT FROM accounts) THEN RAISE EXCEPTION 'unpaid inventory'; END IF;
 PERFORM lite_buy('pay',tx||jsonb_build_object('order_id',b,'payer','company','transaction_no','t2','amount',6800));
 PERFORM lite_buy('pay',tx||jsonb_build_object('order_id',c,'transaction_no','t3','amount',1200));
 PERFORM lite_buy('refund',jsonb_build_object('order_id',b,'transaction_no','refund2','amount',200));
 PERFORM lite_buy('allocate',jsonb_build_object('order_id',c,'target',a,'amount',600));
 PERFORM lite_buy('allocate',jsonb_build_object('order_id',c,'target',b,'amount',600));
 IF (SELECT sum(CASE WHEN refund_of IS NULL THEN amount ELSE -amount END) FROM lite_cash)<>13200
   OR (SELECT sum(amount) FROM lite_cash WHERE payer='personal')<>6600 OR (SELECT sum(amount) FROM lite_allocations)<>1200 THEN RAISE EXCEPTION 'incorrect totals'; END IF;
 sid:=lite_expense('claim',jsonb_build_object('ids',(SELECT jsonb_agg(id) FROM lite_cash WHERE payer='personal')));
 PERFORM lite_expense('settle',jsonb_build_object('claim_id',sid));
 PERFORM lite_buy('pay',tx||jsonb_build_object('order_id',d,'transaction_no','t4','amount',400));
 PERFORM lite_buy('deliver',jsonb_build_object('order_id',d,'quantity',6));
 PERFORM lite_command(gen_random_uuid(),'correct',jsonb_build_object('cash_id',(SELECT id FROM lite_cash WHERE order_id=d),'previous',400,'amount',401));
 PERFORM lite_command(gen_random_uuid(),'correct',jsonb_build_object('cash_id',(SELECT id FROM lite_cash WHERE order_id=d),'previous',401,'amount',400));
 IF (SELECT count(*) FROM lite_amount_changes)<>2 THEN RAISE EXCEPTION 'missing audit'; END IF;
 PERFORM lite_inventory('reserve',jsonb_build_object('order_id',a,'quantity',4));
 IF (SELECT count(*) FROM lite_stock WHERE state='reserved')<>4 THEN RAISE EXCEPTION 'reserve'; END IF;
 FOR j IN SELECT id FROM lite_authorizations LOOP
    INSERT INTO accounts(name,platform,type,credentials,notes) VALUES('demo'||j,'openai','oauth',jsonb_build_object('chatgpt_account_id',j,'access_token','sensitive-placeholder'),'sensitive-notes') RETURNING id INTO aid;
    PERFORM lite_inventory('bind',jsonb_build_object('job_id',j,'account_id',aid));
    IF (SELECT count(*) FROM lite_stock WHERE product='phone' AND state='used')<2 THEN
       PERFORM lite_inventory('consume',jsonb_build_object('unit_id',(SELECT min(id) FROM lite_stock WHERE product='phone' AND state='ready'),'account_id',aid));
    END IF;
 END LOOP;
 IF (SELECT count(*) FROM lite_stock WHERE state='ready' AND product='phone')<>4 OR (SELECT count(*) FROM lite_stock WHERE state='ready' AND product='account')<>6
    OR (SELECT sum(cost) FROM lite_stock WHERE product='phone')<>400 THEN RAISE EXCEPTION 'stock count or rounding'; END IF;
 PERFORM lite_command(gen_random_uuid(),'rebind',jsonb_build_object('unit_id',(SELECT min(id) FROM lite_stock WHERE product='phone' AND state='used'),'previous',(SELECT account_id FROM lite_stock WHERE product='phone' AND state='used' ORDER BY id LIMIT 1),'account_id',aid));
 IF NOT EXISTS(SELECT FROM lite_account_events WHERE kind='purchase' AND after_value='rebind' AND account_id=aid) THEN RAISE EXCEPTION 'source correction'; END IF;
 UPDATE accounts SET status='error',error_message='HTTP 401 demo' WHERE id=aid;
 IF NOT EXISTS(SELECT FROM lite_authorizations WHERE account_id=aid AND status='renew') THEN RAISE EXCEPTION 'reauth missing'; END IF;
 UPDATE accounts SET deleted_at=now() WHERE id=aid;
 IF NOT EXISTS(SELECT FROM lite_removed WHERE account_id=aid) OR EXISTS(SELECT FROM accounts WHERE id=aid AND credentials<>'{}') THEN RAISE EXCEPTION 'retirement'; END IF;
 v:=lite_books();
 IF v::text LIKE '%sensitive-%' THEN RAISE EXCEPTION 'leak'; END IF;
 RAISE NOTICE 'orders %, payment rows %, units %, jobs %',jsonb_array_length(v->'orders'),jsonb_array_length(v->'cash'),jsonb_array_length(v->'stock'),jsonb_array_length(v->'jobs');
END;
$$;
ROLLBACK;
