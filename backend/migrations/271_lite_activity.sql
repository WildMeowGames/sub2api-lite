-- Diagnostic records are separate from the ledger. A failed transaction cannot
-- produce a committed transition. The caller records failures after rollback.
CREATE TABLE lite_activity (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  trace_id text NOT NULL DEFAULT coalesce(nullif(current_setting('lite.trace_id',true),''),'tx-'||txid_current()),
  scope text NOT NULL, step text NOT NULL, outcome text NOT NULL,
  reason text NOT NULL DEFAULT '', account_id bigint, order_id bigint, job_id bigint,
  info jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX lite_activity_time ON lite_activity(occurred_at DESC,id DESC);
CREATE INDEX lite_activity_trace ON lite_activity(trace_id,occurred_at DESC);
CREATE INDEX lite_activity_order ON lite_activity(order_id,occurred_at DESC) WHERE order_id IS NOT NULL;
CREATE INDEX lite_activity_account ON lite_activity(account_id,occurred_at DESC) WHERE account_id IS NOT NULL;
CREATE INDEX lite_activity_job ON lite_activity(job_id,occurred_at DESC) WHERE job_id IS NOT NULL;
CREATE INDEX lite_activity_scope ON lite_activity(scope,occurred_at DESC);
CREATE INDEX lite_activity_problems ON lite_activity(occurred_at DESC) WHERE outcome IN ('retry','failed','attention');

-- Keep one copy of account history. The transaction unifies a verdict, a
-- scheduling change and an automatic authorization request.
ALTER TABLE lite_account_events ADD COLUMN trace_id text;
ALTER TABLE lite_account_events ADD COLUMN check_ms bigint;
ALTER TABLE lite_account_events ALTER COLUMN check_ms SET DEFAULT nullif(current_setting('lite.check_ms',true),'')::bigint;
ALTER TABLE lite_account_events ALTER COLUMN trace_id SET DEFAULT nullif(current_setting('lite.trace_id',true),'');
CREATE INDEX lite_events_trace ON lite_account_events((coalesce(trace_id,'tx-'||operation)),observed_at DESC);
CREATE INDEX lite_events_time ON lite_account_events(observed_at DESC,(-id) DESC);

CREATE VIEW lite_activity_feed AS
 SELECT id,occurred_at,trace_id,scope,step,outcome,reason,account_id,order_id,job_id,info FROM lite_activity
 UNION ALL
 SELECT -id,observed_at,coalesce(trace_id,'tx-'||operation),'account',kind,
   CASE WHEN kind='quota_query' AND after_value<>'ok' OR kind='auth' AND after_value IN ('401','error')
       OR kind='reauth' AND after_value='failed' THEN 'failed'
     WHEN kind='check' AND after_value<>'healthy' OR kind='reauth' AND after_value='waiting'
       OR after_value IN ('exhausted','limited') THEN 'attention' ELSE 'ok' END,
   coalesce(detail->>'reason',''),account_id,(detail->>'order_id')::bigint,(detail->>'job_id')::bigint,
   jsonb_strip_nulls(jsonb_build_object('source',source,'before',before_value,'after',after_value,
     'http_status',detail->'http_status','duration_ms',coalesce(detail->'duration_ms',CASE WHEN kind='check' THEN to_jsonb(check_ms) END),'version',detail->'version','model',detail->'model',
     'interval_minutes',detail->'interval_minutes','unit_id',detail->'unit_id','until',detail->'until'))
 FROM lite_account_events;

-- Record background transitions too, including reservation releases caused by
-- expiration, refunds or a job being skipped. No raw record or label is copied.
CREATE FUNCTION lite_activity_transition() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_TABLE_NAME='lite_authorizations' THEN
    IF TG_OP='UPDATE' AND (OLD.status,OLD.attempts,OLD.reason) IS NOT DISTINCT FROM
        (NEW.status,NEW.attempts,NEW.reason) THEN RETURN NULL; END IF;
    INSERT INTO lite_activity(scope,step,outcome,reason,account_id,order_id,job_id,info)
      VALUES('authorization','job_state',
        CASE WHEN NEW.status='failed' THEN 'failed' WHEN NEW.status='waiting' THEN 'attention'
             WHEN NEW.status='checking' THEN 'started' ELSE 'ok' END,NEW.reason,NEW.account_id,
        (SELECT order_id FROM lite_units WHERE id=NEW.unit_id),NEW.id,
        jsonb_strip_nulls(jsonb_build_object('unit_id',NEW.unit_id,'before',OLD.status,
           'after',NEW.status,'attempt',NEW.attempts,
           'duration_ms',CASE WHEN OLD.status='checking' THEN greatest(0,round(extract(epoch FROM NEW.updated_at-OLD.updated_at)*1000)) END)));
 ELSIF TG_TABLE_NAME='lite_entitlements' THEN
    INSERT INTO lite_activity(scope,step,outcome,order_id,job_id,info)
      VALUES('inventory','hold_state',CASE WHEN NEW.state='uncertain' THEN 'attention' ELSE 'ok' END,
        (SELECT order_id FROM lite_units WHERE id=NEW.unit_id),NEW.job_id,
        jsonb_strip_nulls(jsonb_build_object('unit_id',NEW.unit_id,'hold_id',NEW.id,'before',OLD.state,'after',NEW.state)));
 ELSIF TG_TABLE_NAME='lite_receipts' THEN
    INSERT INTO lite_activity(scope,step,outcome,order_id,info)
      VALUES('purchase','receipt_state','ok',NEW.order_id,jsonb_strip_nulls(jsonb_build_object(
        'receipt_id',NEW.id,'after',NEW.payment_state,'quantity',NEW.quantity,'delivered',NEW.delivered)));
 ELSIF TG_TABLE_NAME='lite_cash' THEN
    INSERT INTO lite_activity(scope,step,outcome,order_id,info)
      VALUES('finance',CASE WHEN TG_OP='INSERT' THEN CASE WHEN NEW.refund_of IS NULL THEN 'payment_posted'
         ELSE 'refund_posted' END WHEN OLD.claim_id IS DISTINCT FROM NEW.claim_id THEN 'claim_line'
         ELSE 'amount_changed' END,'ok',NEW.order_id,
         jsonb_strip_nulls(jsonb_build_object('cash_id',NEW.id,'claim_id',NEW.claim_id,'refund_of',NEW.refund_of,
           'amount',NEW.amount,'previous_amount',OLD.amount)));
 END IF;
 RETURN NULL;
END;
$$;
CREATE TRIGGER lite_job_activity AFTER INSERT OR UPDATE OF status,attempts,reason ON lite_authorizations
 FOR EACH ROW EXECUTE FUNCTION lite_activity_transition();
CREATE TRIGGER lite_hold_activity AFTER INSERT OR UPDATE OF state ON lite_entitlements
 FOR EACH ROW EXECUTE FUNCTION lite_activity_transition();
CREATE TRIGGER lite_receipt_activity AFTER INSERT ON lite_receipts
 FOR EACH ROW EXECUTE FUNCTION lite_activity_transition();
CREATE TRIGGER lite_cash_activity AFTER INSERT OR UPDATE OF amount,claim_id ON lite_cash
 FOR EACH ROW EXECUTE FUNCTION lite_activity_transition();
