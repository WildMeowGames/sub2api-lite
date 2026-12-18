CREATE TABLE account_refresh_config (
    id smallint PRIMARY KEY CHECK (id = 1),
    enabled boolean NOT NULL DEFAULT false,
    interval_minutes integer NOT NULL DEFAULT 2 CHECK (interval_minutes BETWEEN 1 AND 1440),
    last_started_at timestamptz
);
INSERT INTO account_refresh_config (id) VALUES (1);

-- A completed authentication check and a transient retry delay have different
-- meanings. Neither timestamp changes the last observed quota windows.
ALTER TABLE accounts
    ADD COLUMN auth_checked_at timestamptz,
    ADD COLUMN quota_retry_at timestamptz;

UPDATE accounts
SET auth_checked_at = (audio_check->>'checked_at')::timestamptz
WHERE deleted_at IS NULL AND platform='openai' AND type='oauth'
  AND (audio_check->>'verdict' IN ('healthy','degraded') OR audio_check->>'http_status'='401');
