BEGIN;
DO $$
DECLARE
 a bigint; t bigint; j bigint; k bigint; req uuid:=gen_random_uuid(); submitted jsonb; h bigint; uid bigint; aid bigint;
 draft jsonb:='{"platform":"manual","source_id":"repro","shop":"模拟商店","product":"account","quantity":1,"title":"任务归属回放","method":"wechat","currency":"CNY"}';
 tx jsonb:='{"transaction_no":"TEST-A","merchant_order":"REPRO-A","amount":1000,"currency":"CNY","payer":"personal","payee":"test","operator_name":"tester"}';
BEGIN
 a:=lite_buy('order',draft); t:=lite_buy('order',draft||'{"product":"phone"}');
 PERFORM lite_buy('pay',tx||jsonb_build_object('order_id',a));
 PERFORM lite_buy('pay',tx||jsonb_build_object('order_id',t,'transaction_no','TEST-T','merchant_order','REPRO-T'));
 PERFORM lite_buy('deliver',jsonb_build_object('order_id',a,'quantity',1));
 PERFORM lite_buy('deliver',jsonb_build_object('order_id',t,'quantity',1));
 PERFORM lite_inventory('reserve',jsonb_build_object('order_id',a,'quantity',1));
 SELECT id INTO STRICT j FROM lite_authorizations WHERE unit_id IN (SELECT id FROM lite_units WHERE order_id=a);
 SELECT id INTO STRICT uid FROM lite_units WHERE order_id=t;
 h:=lite_entitlement('hold_phone',jsonb_build_object('job_id',j,'unit_id',uid));
 UPDATE lite_entitlements SET reserved_at=now()-interval '5 minutes' WHERE id=h;
 PERFORM lite_entitlement('uncertain_phone',jsonb_build_object('job_id',j,'hold_id',h,'review_reason','network','delivery_result','received','service_ref','R-1'));
 PERFORM lite_inventory('skip',jsonb_build_object('job_id',j));
 PERFORM lite_inventory('reserve',jsonb_build_object('order_id',a,'quantity',1));
 SELECT id INTO STRICT k FROM lite_authorizations WHERE unit_id IN (SELECT id FROM lite_units WHERE order_id=a) AND id<>j;
 INSERT INTO accounts(name,platform,type,credentials) VALUES('synthetic','openai','oauth','{"chatgpt_account_id":"test"}') RETURNING id INTO aid;
 PERFORM lite_inventory('bind',jsonb_build_object('job_id',k,'account_id',aid));
 submitted:=jsonb_build_object('job_id',j,'hold_id',h,'observed_at',now()-interval '4 minutes',
   'previous_review',(SELECT max(id) FROM lite_phone_reviews WHERE hold_id=h));
 BEGIN
   PERFORM lite_run_command(req,'spent_phone',submitted||'{"delivery_result":"missing"}','inventory');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='charge regressed a confirmed delivery';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 BEGIN
   -- Exercise full refund before the delayed charge, then roll only this branch back.
   PERFORM lite_buy('refund',jsonb_build_object('order_id',t,'transaction_no','TEST-R','amount',1000));
   PERFORM lite_release_inactive_jobs();
   IF NOT EXISTS(SELECT FROM lite_entitlements WHERE id=h AND state='uncertain') THEN RAISE EXCEPTION 'refund ended review'; END IF;
   PERFORM lite_run_command(req,'spent_phone',submitted,'inventory');
   IF NOT EXISTS(SELECT FROM lite_stock WHERE id=uid AND state='used' AND account_id IS NULL AND cost=0 AND void_at IS NOT NULL)
     OR (SELECT used FROM lite_order_summary WHERE id=t)<>1
     OR EXISTS(SELECT FROM lite_account_events WHERE account_id=aid AND after_value='consume' AND detail->>'unit_id'=uid::text)
   THEN RAISE EXCEPTION 'full refund and late charge diverged'; END IF;
   RAISE EXCEPTION USING ERRCODE='P9999';
 EXCEPTION WHEN SQLSTATE 'P9999' THEN NULL; END;
 UPDATE lite_units SET expires_at=now()-interval '1 minute' WHERE id=uid;
 PERFORM lite_release_inactive_jobs();
 IF NOT EXISTS(SELECT FROM lite_entitlements WHERE id=h AND state='uncertain') OR
    NOT EXISTS(SELECT FROM lite_stock WHERE id=uid AND state='expired')
 THEN RAISE EXCEPTION 'expiration released unknown charge'; END IF;
 PERFORM lite_run_command(req,'spent_phone',submitted,'inventory');
 PERFORM lite_run_command(req,'spent_phone',submitted,'inventory');
 IF NOT EXISTS(SELECT FROM lite_stock WHERE id=uid AND state='used' AND used_at=now()-interval '4 minutes' AND account_id IS NULL AND cost=1000)
   OR NOT EXISTS(SELECT FROM lite_phone_attribution WHERE unit_id=uid AND reason='no_owner' AND target_unit IS NULL)
   OR (SELECT count(*) FROM lite_phone_reviews WHERE hold_id=h)<>2
   OR NOT EXISTS(SELECT FROM lite_phone_reviews WHERE hold_id=h AND service_ref='R-1' AND billing='used'
                  AND delivery='received' AND occurred_at<recorded_at)
   OR NOT EXISTS(SELECT FROM lite_activity WHERE trace_id=req::text AND step='phone_review' AND job_id=j
                 AND account_id IS NULL AND info->>'job_status'='skipped')
 THEN RAISE EXCEPTION 'reused account stock claimed charge or review was lost'; END IF;
 submitted:=jsonb_build_object('account_id',aid,'unit_id',uid,'previous',NULL);
 PERFORM lite_run_command(gen_random_uuid(),'rebind',submitted,'inventory');
 IF (SELECT account_id FROM lite_stock WHERE id=uid) IS DISTINCT FROM aid
   OR NOT EXISTS(SELECT FROM lite_phone_attribution WHERE unit_id=uid AND reason='no_source' AND target_unit IS NULL)
 THEN RAISE EXCEPTION 'manual correction linked a future source'; END IF;
 BEGIN
   PERFORM lite_run_command(gen_random_uuid(),'rebind',submitted,'inventory');
   RAISE EXCEPTION USING ERRCODE='XX000',MESSAGE='stale correction accepted';
 EXCEPTION WHEN raise_exception THEN NULL; END;
 RAISE NOTICE 'skipped job, re-reservation, late charge, refund, expiry, earlier bill and owner correction passed';
END;$$;
ROLLBACK;
