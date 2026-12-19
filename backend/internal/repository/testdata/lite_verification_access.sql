-- No worker can see these test identities before rollback.
BEGIN;
DO $$
DECLARE
 aid bigint; jid bigint; issue text; action text; opt_in boolean;
BEGIN
 FOREACH issue IN ARRAY ARRAY['email_verification_required','phone_verification_required'] LOOP
   INSERT INTO accounts(name,platform,type,credentials,extra)
   VALUES('Verification test','openai','oauth','{"access_token":"old"}','{"note":"keep"}') RETURNING id INTO aid;
   UPDATE accounts SET extra=extra||'{"privacy_mode":"training_set_failed"}' WHERE id=aid;
   INSERT INTO lite_authorizations(account_id,status,phase,reason,automatic)
   VALUES(aid,'failed','login_failed',issue,true) RETURNING id INTO jid;
   ASSERT (SELECT status='error' AND NOT schedulable FROM accounts WHERE id=aid);
   ASSERT EXISTS (SELECT FROM lite_current_access WHERE account_id=aid AND category='verification');
   -- Clearing a 401, enabling scheduling and stale credential writes cannot
   -- impersonate a successful manual reauthorization.
   UPDATE accounts SET status='active',error_message='',schedulable=true WHERE id=aid;
   ASSERT (SELECT status='error' AND NOT schedulable FROM accounts WHERE id=aid);
   ASSERT (SELECT status='failed' AND reason=issue FROM lite_authorizations WHERE id=jid);
   FOREACH action IN ARRAY ARRAY['pause','retry','skip'] LOOP
     BEGIN
       PERFORM lite_inventory(action,jsonb_build_object('job_id',jid));
       RAISE EXCEPTION 'task action cleared the verification requirement';
     EXCEPTION WHEN raise_exception THEN
       ASSERT SQLERRM LIKE '该账号需二验%';
     END;
   END LOOP;
   ASSERT EXISTS (SELECT FROM lite_current_access WHERE account_id=aid AND category='verification');
   BEGIN
     UPDATE accounts SET credentials='{"access_token":"stale"}' WHERE id=aid;
     RAISE EXCEPTION 'unverified credential change succeeded';
   EXCEPTION WHEN raise_exception THEN
     ASSERT SQLERRM LIKE '该账号需二验%';
   END;
   ASSERT (SELECT credentials->>'access_token'='old' FROM accounts WHERE id=aid);
   UPDATE account_automation_config SET training_enabled=NOT training_enabled WHERE id=1 RETURNING training_enabled INTO opt_in;
   ASSERT (SELECT extra->>'privacy_mode'='training_set_failed' FROM accounts WHERE id=aid);
   -- The manual handler verifies the new credentials first, then closes the
   -- matching job and saves the account in a single transaction.
   UPDATE lite_authorizations SET status='done',reason='verified',phase='login_complete' WHERE id=jid;
   UPDATE accounts SET credentials='{"access_token":"verified"}',status='active',error_message='' WHERE id=aid;
   ASSERT NOT EXISTS (SELECT FROM lite_current_access WHERE account_id=aid);
   ASSERT (SELECT status='active' AND NOT schedulable AND extra->>'privacy_mode'='training_pending'
     AND extra->'training_allowed'=to_jsonb(opt_in) AND extra->>'note'='keep' FROM accounts WHERE id=aid);
   UPDATE accounts SET schedulable=true WHERE id=aid;
   ASSERT (SELECT schedulable FROM accounts WHERE id=aid);
   INSERT INTO lite_authorizations(account_id,status,phase,reason,automatic)
    VALUES(aid,'failed','login_failed',issue,true);
   PERFORM lite_save_deleted_account(aid,'renew');
   ASSERT EXISTS (SELECT FROM lite_current_access WHERE account_id=aid AND category='deleted');
 END LOOP;
END;
$$;
ROLLBACK;
