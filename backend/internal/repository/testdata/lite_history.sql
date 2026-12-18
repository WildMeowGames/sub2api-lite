-- Run on an isolated empty Lite database using psql -v ON_ERROR_STOP=1.
BEGIN;
INSERT INTO accounts(name,platform,type,credentials,notes) VALUES('demo','openai','oauth','{"access_token":"sensitive-placeholder"}','sensitive-notes');
UPDATE accounts SET status='error',error_message='HTTP 401 example' WHERE name='demo';
UPDATE accounts SET status='active',error_message=NULL WHERE name='demo';
UPDATE accounts SET extra='{"codex_5h_used_percent":100,"codex_usage_updated_at":"2026-01-01T00:03:04Z","codex_5h_reset_at":"2026-01-01T01:00:00Z"}' WHERE name='demo';
UPDATE accounts SET extra='{"codex_5h_used_percent":5,"codex_usage_updated_at":"2026-01-01T01:03:04Z","codex_5h_reset_at":"2026-01-01T05:00:00Z"}' WHERE name='demo';
UPDATE accounts SET audio_check='{"verdict":"healthy","automatic":true,"checked_at":"2026-01-01T01:03:05Z"}' WHERE name='demo';
UPDATE accounts SET schedulable=false,audio_check='{"verdict":"degraded","reason":"audio_unsupported","automatic":true,"checked_at":"2026-01-01T01:05:05Z"}' WHERE name='demo';
UPDATE accounts SET extra='{"codex_5h_used_percent":50,"codex_usage_updated_at":"2026-13-01T01:03:04Z"}' WHERE name='demo';
UPDATE accounts SET deleted_at=now() WHERE name='demo';

DO $$ BEGIN
 IF (SELECT count(*) FROM lite_quota_samples)<>2 OR
    (SELECT array_agg(after_value ORDER BY id) FROM lite_account_events)
        IS DISTINCT FROM ARRAY['added','401','active','exhausted','reset','healthy','degraded','degraded','removed']
    OR EXISTS(SELECT FROM lite_account_events e WHERE e::text LIKE '%sensitive-%')
 THEN RAISE EXCEPTION 'unexpected history'; END IF;
END;$$;
ROLLBACK;
