-- Older manual checks saved the verdict without pausing scheduling. Apply the
-- latest explicit rejection once, preserving the original test and pause history.
WITH paused AS (
    UPDATE accounts
       SET schedulable = false, updated_at = now()
     WHERE deleted_at IS NULL AND platform = 'openai' AND schedulable
       AND audio_check->>'verdict' = 'degraded'
       AND audio_check->>'reason' = 'audio_unsupported'
    RETURNING id
)
INSERT INTO scheduler_outbox(event_type, account_id)
SELECT 'account_changed', id FROM paused;
