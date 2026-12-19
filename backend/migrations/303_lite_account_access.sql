-- A verified manual sign-in closes the current challenge in the same
-- transaction as the credential change. Until then, neither a stale check nor
-- ordinary account maintenance may clear the error or replace the identity.
CREATE FUNCTION lite_keep_verification() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF EXISTS (SELECT FROM lite_current_access c WHERE c.account_id=OLD.id AND c.category='verification') THEN
   IF NEW.credentials IS DISTINCT FROM OLD.credentials THEN
     RAISE EXCEPTION '该账号需二验，请手动重新登录';
   END IF;
   NEW.status := 'error';
   NEW.schedulable := false;
   IF coalesce(NEW.error_message,'')='' THEN
     NEW.error_message := OLD.error_message;
   END IF;
 END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER lite_keep_verification BEFORE UPDATE OF status,error_message,schedulable,credentials ON accounts
 FOR EACH ROW WHEN (NEW.deleted_at IS NULL AND OLD.platform='openai' AND OLD.type='oauth'
   AND OLD.parent_account_id IS NULL AND (NEW.status='active' OR NEW.schedulable
     OR NEW.credentials IS DISTINCT FROM OLD.credentials OR NEW.error_message IS DISTINCT FROM OLD.error_message))
 EXECUTE FUNCTION lite_keep_verification();

-- Exclude newly challenged accounts from scheduling immediately. An existing
-- manual pause stays in place after a successful sign-in.
CREATE FUNCTION lite_pause_verification() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 WITH paused AS (
   UPDATE accounts a SET status='error',schedulable=false,updated_at=now()
   WHERE a.id=NEW.account_id AND a.deleted_at IS NULL AND (a.status<>'error' OR a.schedulable)
     AND EXISTS (SELECT FROM lite_current_access c WHERE c.job_id=NEW.id AND c.category='verification')
   RETURNING a.id
 )
 INSERT INTO scheduler_outbox(event_type,account_id) SELECT 'account_changed',id FROM paused;
 RETURN NULL;
END;
$$;
CREATE TRIGGER lite_pause_verification AFTER INSERT OR UPDATE OF status,reason ON lite_authorizations
 FOR EACH ROW WHEN (NEW.account_id IS NOT NULL AND NEW.status='failed'
  AND NEW.reason IN ('email_verification_required','phone_verification_required'))
 EXECUTE FUNCTION lite_pause_verification();

WITH paused AS (
 UPDATE accounts a SET status='error',schedulable=false,updated_at=now()
 WHERE a.deleted_at IS NULL AND (a.status<>'error' OR a.schedulable)
   AND EXISTS (SELECT FROM lite_current_access c WHERE c.account_id=a.id AND c.category='verification')
 RETURNING a.id
)
INSERT INTO scheduler_outbox(event_type,account_id) SELECT 'account_changed',id FROM paused;

-- A global change intentionally skips signed-out accounts. Reconcile against
-- the current choice on recovery, without replaying confirmed settings.
CREATE FUNCTION lite_resume_training_sharing() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE enabled boolean;
BEGIN
 IF NEW.status='active' AND NOT EXISTS (SELECT FROM lite_current_access c WHERE c.account_id=NEW.id) THEN
   SELECT training_enabled INTO STRICT enabled FROM account_automation_config WHERE id=1 FOR SHARE;
   IF NEW.extra->'training_allowed' IS DISTINCT FROM to_jsonb(enabled)
     OR NEW.extra->>'privacy_mode' IS DISTINCT FROM (CASE WHEN enabled THEN 'training_on' ELSE 'training_off' END) THEN
     NEW.extra := coalesce(NEW.extra,'{}'::jsonb) ||
        jsonb_build_object('training_allowed',enabled,'privacy_mode','training_pending');
   END IF;
 END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER lite_resume_training_sharing BEFORE UPDATE OF status,credentials ON accounts
 FOR EACH ROW WHEN (NEW.platform='openai' AND NEW.type='oauth' AND NEW.parent_account_id IS NULL
   AND NEW.deleted_at IS NULL AND NEW.status='active'
   AND NEW.extra->'synthetic_ui_test' IS DISTINCT FROM 'true'::jsonb
   AND nullif(btrim(NEW.credentials->>'access_token'),'') IS NOT NULL
   AND (OLD.status<>'active' OR nullif(btrim(OLD.credentials->>'access_token'),'') IS NULL))
 EXECUTE FUNCTION lite_resume_training_sharing();
