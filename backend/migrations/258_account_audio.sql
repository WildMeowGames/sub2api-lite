CREATE TABLE IF NOT EXISTS account_audio_config (
    id smallint PRIMARY KEY CHECK (id = 1),
    enabled boolean NOT NULL DEFAULT true,
    interval_minutes integer NOT NULL DEFAULT 2 CHECK (interval_minutes BETWEEN 1 AND 1440),
    revision bigint NOT NULL DEFAULT 1,
    last_scan_at timestamptz,
    enabled_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO account_audio_config (id) VALUES (1) ON CONFLICT DO NOTHING;

ALTER TABLE accounts
    ADD COLUMN IF NOT EXISTS audio_check jsonb,
    ADD COLUMN IF NOT EXISTS disabled_at timestamptz,
    ADD COLUMN IF NOT EXISTS disable_reason text;

-- Keep the start of a pause immutable while retests refine its cause.
CREATE OR REPLACE FUNCTION lite_account_disable_info() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND (OLD.credentials->>'chatgpt_account_id') IS DISTINCT FROM (NEW.credentials->>'chatgpt_account_id') THEN
        NEW.audio_check := NULL;
        NEW.disable_reason := NULL;
    END IF;
    IF NEW.schedulable THEN
        NEW.disabled_at := NULL;
        NEW.disable_reason := NULL;
    ELSE
        IF TG_OP = 'INSERT' OR OLD.schedulable THEN
            NEW.disabled_at := clock_timestamp();
            NEW.disable_reason := 'manual';
        END IF;
        IF NEW.audio_check->>'verdict' = 'degraded' THEN
            NEW.disable_reason := 'degraded';
        ELSE
            NEW.disable_reason := COALESCE(NEW.disable_reason, 'manual');
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS lite_account_disable_info ON accounts;
CREATE TRIGGER lite_account_disable_info BEFORE INSERT OR UPDATE OF schedulable, audio_check, credentials
ON accounts FOR EACH ROW EXECUTE FUNCTION lite_account_disable_info();

-- No reliable pause timestamp predates this migration.
UPDATE accounts SET disable_reason = 'manual'
WHERE deleted_at IS NULL AND NOT schedulable AND disable_reason IS NULL;
