-- Only transitions observed by this installation. Never copy credentials, notes,
-- raw error messages, request content or the entire account into this journal.
CREATE TABLE lite_account_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account_id bigint NOT NULL,
    observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    operation bigint NOT NULL DEFAULT txid_current(),
    kind text NOT NULL,
    source text NOT NULL,
    before_value text,
    after_value text NOT NULL,
    detail jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX lite_events_by_account ON lite_account_events(account_id,observed_at DESC,id DESC);
CREATE INDEX lite_events_by_kind ON lite_account_events(kind,observed_at DESC,account_id);

CREATE TABLE lite_quota_samples (
    account_id bigint NOT NULL,
    observed_at timestamptz NOT NULL,
    source text NOT NULL,
    five_used double precision,
    seven_used double precision,
    five_reset timestamptz,
    seven_reset timestamptz,
    PRIMARY KEY(account_id,observed_at)
);

CREATE TABLE lite_account_load (
    account_id bigint NOT NULL,
    minute timestamptz NOT NULL,
    peak integer NOT NULL,
    starts integer NOT NULL,
    busy_ms bigint NOT NULL,
    levels_ms jsonb NOT NULL,
    PRIMARY KEY(account_id,minute)
);

-- Input can include user-imported extra fields. A malformed sample must not
-- interrupt authentication, quota refresh or a request.
CREATE FUNCTION lite_observed_time(v text) RETURNS timestamptz LANGUAGE plpgsql STABLE STRICT AS $$
BEGIN
    IF v ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}T' THEN RETURN v::timestamptz; END IF;
    RETURN NULL;
EXCEPTION WHEN data_exception THEN RETURN NULL;
END;
$$;

CREATE FUNCTION lite_used_percent(v text) RETURNS double precision LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT CASE WHEN v ~ '^[0-9]{1,4}([.][0-9]+)?$' THEN v::double precision END
$$;

CREATE FUNCTION lite_record_account_changes() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    src text := COALESCE(NULLIF(current_setting('lite.event_source',true),''),'system');
    audio jsonb := NEW.audio_check;
    sample_at timestamptz;
    win text;
    prev_used double precision;
    curr_used double precision;
    prev_reset timestamptz;
    curr_reset timestamptz;
    v_before text;
    v_after text;
BEGIN
    IF NEW.platform <> 'openai' OR NEW.parent_account_id IS NOT NULL THEN RETURN NULL; END IF;
    IF NEW.deleted_at IS NOT NULL THEN
        IF TG_OP='UPDATE' AND OLD.deleted_at IS NULL THEN
            INSERT INTO lite_account_events(account_id,kind,source,after_value)
            VALUES(NEW.id,'account',src,'removed');
        END IF;
        RETURN NULL;
    END IF;
    IF TG_OP='INSERT' THEN
        INSERT INTO lite_account_events(account_id,kind,source,after_value,detail)
        VALUES(NEW.id,'account','local','added',jsonb_build_object('status',NEW.status,'schedulable',NEW.schedulable));
        RETURN NULL;
    END IF;
    IF audio IS NOT NULL AND audio IS DISTINCT FROM OLD.audio_check THEN
        src := CASE WHEN audio->>'automatic'='true' THEN 'automatic_check' ELSE 'manual_check' END;
        INSERT INTO lite_account_events(account_id,observed_at,kind,source,before_value,after_value,detail)
        VALUES(NEW.id,COALESCE(lite_observed_time(audio->>'checked_at'),clock_timestamp()),
            'check',src,OLD.audio_check->>'verdict',COALESCE(audio->>'verdict','inconclusive'),
            jsonb_strip_nulls(jsonb_build_object('reason',audio->'reason','http_status',audio->'http_status',
                'model',audio->'model','version',audio->'version','interval_minutes',audio->'interval_minutes')));
    END IF;
    IF NEW.status IS DISTINCT FROM OLD.status OR
       (NEW.status='error' AND (NEW.error_message LIKE 'HTTP 401%') IS DISTINCT FROM (OLD.error_message LIKE 'HTTP 401%')) THEN
        INSERT INTO lite_account_events(account_id,kind,source,before_value,after_value)
        VALUES(NEW.id,'auth',src,
          CASE WHEN OLD.status='error' AND OLD.error_message LIKE 'HTTP 401%' THEN '401' ELSE OLD.status END,
          CASE WHEN NEW.status='error' AND NEW.error_message LIKE 'HTTP 401%' THEN '401' ELSE NEW.status END);
    END IF;
    IF NEW.credentials->>'chatgpt_account_id' IS DISTINCT FROM OLD.credentials->>'chatgpt_account_id' THEN
        INSERT INTO lite_account_events(account_id,kind,source,after_value)
        VALUES(NEW.id,'identity',src,'changed');
    ELSIF NEW.credentials->>'access_token' IS DISTINCT FROM OLD.credentials->>'access_token' THEN
        INSERT INTO lite_account_events(account_id,kind,source,after_value)
        VALUES(NEW.id,'auth',src,'renewed');
    END IF;
    IF NEW.schedulable IS DISTINCT FROM OLD.schedulable OR NEW.disable_reason IS DISTINCT FROM OLD.disable_reason THEN
        INSERT INTO lite_account_events(account_id,kind,source,before_value,after_value)
        VALUES(NEW.id,'schedule',CASE WHEN src <> 'system' THEN src
            WHEN NEW.expires_at <= now() AND NOT NEW.schedulable THEN 'expiry' ELSE 'local' END,
            CASE WHEN OLD.schedulable THEN 'enabled' ELSE COALESCE(OLD.disable_reason,'manual') END,
            CASE WHEN NEW.schedulable THEN 'enabled' ELSE COALESCE(NEW.disable_reason,'manual') END);
    END IF;
    FOR win,v_before,v_after IN SELECT * FROM (VALUES
        ('rate_limit',OLD.rate_limit_reset_at::text,NEW.rate_limit_reset_at::text),
        ('overload',OLD.overload_until::text,NEW.overload_until::text),
        ('restricted',OLD.temp_unschedulable_until::text,NEW.temp_unschedulable_until::text)
    ) AS t(kind,prev,curr) WHERE prev IS DISTINCT FROM curr LOOP
        INSERT INTO lite_account_events(account_id,kind,source,before_value,after_value,detail)
        VALUES(NEW.id,win,src,
            CASE WHEN v_before IS NULL THEN 'clear' ELSE 'limited' END,
            CASE WHEN v_after::timestamptz>now() THEN 'limited' ELSE 'clear' END,
            jsonb_strip_nulls(jsonb_build_object('until',v_after::timestamptz)));
    END LOOP;
    IF NEW.extra->>'codex_usage_updated_at' IS DISTINCT FROM OLD.extra->>'codex_usage_updated_at' THEN
        src := CASE WHEN NEW.extra->>'codex_usage_source'='business' THEN 'business' ELSE 'quota' END;
        sample_at := lite_observed_time(NEW.extra->>'codex_usage_updated_at');
        IF sample_at IS NULL OR sample_at < COALESCE(lite_observed_time(OLD.extra->>'codex_usage_updated_at'),'-infinity')
            OR sample_at > now()+interval '1 minute' THEN RETURN NULL; END IF;
        INSERT INTO lite_quota_samples(account_id,observed_at,source,five_used,seven_used,five_reset,seven_reset)
        VALUES(NEW.id,sample_at,src,lite_used_percent(NEW.extra->>'codex_5h_used_percent'),
            lite_used_percent(NEW.extra->>'codex_7d_used_percent'),lite_observed_time(NEW.extra->>'codex_5h_reset_at'),
            lite_observed_time(NEW.extra->>'codex_7d_reset_at')) ON CONFLICT DO NOTHING;
        FOREACH win IN ARRAY ARRAY['5h','7d'] LOOP
            prev_used := lite_used_percent(OLD.extra->>('codex_'||win||'_used_percent'));
            curr_used := lite_used_percent(NEW.extra->>('codex_'||win||'_used_percent'));
            prev_reset := lite_observed_time(OLD.extra->>('codex_'||win||'_reset_at'));
            curr_reset := lite_observed_time(NEW.extra->>('codex_'||win||'_reset_at'));
            IF curr_used IS NULL THEN CONTINUE; END IF;
            IF prev_reset<=sample_at AND curr_reset>prev_reset OR prev_used>=100 AND curr_used<100 THEN
                INSERT INTO lite_account_events(account_id,kind,source,before_value,after_value)
                VALUES(NEW.id,win,src,CASE WHEN prev_used>=100 THEN 'exhausted' ELSE 'available' END,'reset');
            END IF;
            IF curr_used>=100 AND (prev_used IS NULL OR prev_used<100 OR prev_reset<=sample_at AND curr_reset>prev_reset) THEN
                INSERT INTO lite_account_events(account_id,kind,source,after_value) VALUES(NEW.id,win,src,'exhausted');
            END IF;
        END LOOP;
    END IF;
    RETURN NULL;
END;
$$;

CREATE TRIGGER lite_record_account_changes AFTER INSERT OR UPDATE OF audio_check, status, error_message,
    credentials, schedulable, disable_reason, rate_limit_reset_at, overload_until,
    temp_unschedulable_until, extra, deleted_at ON accounts
FOR EACH ROW EXECUTE FUNCTION lite_record_account_changes();
