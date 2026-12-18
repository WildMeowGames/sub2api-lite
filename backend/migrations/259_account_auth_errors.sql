-- Backfill only the latest failed audio check on an unchanged account. A newer
-- login, edit or successful request supersedes an earlier authentication error.
WITH changed AS (
    UPDATE accounts
    SET status = 'error',
        error_message = 'HTTP 401 · 上游认证失败，请重新查询额度或重新授权',
        updated_at = now()
    WHERE deleted_at IS NULL AND platform = 'openai' AND status = 'active'
      AND audio_check->>'http_status' = '401'
      AND updated_at <= (audio_check->>'checked_at')::timestamptz
      AND (last_used_at IS NULL OR last_used_at <= (audio_check->>'checked_at')::timestamptz)
    RETURNING id
)
INSERT INTO scheduler_outbox (event_type, account_id)
SELECT 'account_changed', id FROM changed;
