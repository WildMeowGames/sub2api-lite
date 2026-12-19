-- Generic task actions clear the reason on retry, pause or skip. For an
-- existing account that would silently turn a challenge into a normal 401.
-- Keep the failed task until the manual authorization transaction completes,
-- or a confirmed upstream deletion supersedes it.
CREATE FUNCTION lite_keep_verification_job() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.status='done' AND NEW.reason='verified' AND NEW.phase='login_complete'
    AND NEW.account_id=OLD.account_id THEN
   RETURN NEW;
 END IF;
 IF EXISTS (SELECT FROM lite_current_access c WHERE c.job_id=OLD.id AND c.category='verification')
    AND EXISTS (SELECT FROM accounts a WHERE a.id=OLD.account_id AND a.deleted_at IS NULL) THEN
   RAISE EXCEPTION '该账号需二验，请手动重新登录';
 END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER lite_keep_verification_job BEFORE UPDATE OF status,reason,account_id ON lite_authorizations
 FOR EACH ROW WHEN (OLD.account_id IS NOT NULL AND OLD.status='failed'
   AND OLD.reason IN ('email_verification_required','phone_verification_required')
   AND (NEW.status,NEW.reason,NEW.account_id) IS DISTINCT FROM (OLD.status,OLD.reason,OLD.account_id))
 EXECUTE FUNCTION lite_keep_verification_job();
