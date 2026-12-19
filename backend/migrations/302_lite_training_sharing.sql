-- New installations opt in by default. Never turn an existing opt-out into
-- an opt-in on upgrade, including an unconfirmed attempt to opt out.
ALTER TABLE account_automation_config ADD COLUMN training_enabled boolean NOT NULL DEFAULT true;
UPDATE account_automation_config SET training_enabled=false
 WHERE id=1 AND EXISTS (
    SELECT FROM accounts WHERE deleted_at IS NULL AND platform='openai' AND type='oauth'
      AND parent_account_id IS NULL
      AND extra->'synthetic_ui_test' IS DISTINCT FROM 'true'::jsonb
      AND (extra->>'privacy_mode'='training_off' OR extra->'training_allowed'='false'::jsonb OR
           (extra->'training_allowed' IS DISTINCT FROM 'true'::jsonb AND extra->>'privacy_mode' IS DISTINCT FROM 'training_on'))
 );

-- Keep confirmed settings and existing failure information. Inventory logins
-- from earlier versions used "pending" instead of "training_pending".
UPDATE accounts a SET extra=coalesce(a.extra,'{}'::jsonb) ||
    jsonb_build_object('training_allowed',c.training_enabled,'privacy_mode','training_pending'),
    updated_at=now()
 FROM account_automation_config c
 WHERE c.id=1 AND a.platform='openai' AND a.type='oauth' AND a.deleted_at IS NULL
   AND a.parent_account_id IS NULL
   AND a.extra->'synthetic_ui_test' IS DISTINCT FROM 'true'::jsonb
   AND NOT EXISTS (SELECT FROM lite_upstream_deletions d WHERE d.account_id=a.id)
   AND (a.extra->'training_allowed' IS DISTINCT FROM to_jsonb(c.training_enabled)
        OR coalesce(a.extra->>'privacy_mode','') NOT IN
          (CASE WHEN c.training_enabled THEN 'training_on' ELSE 'training_off' END,
           'training_pending','training_set_failed','training_set_cf_blocked'));

-- Both the regular account API and inventory login insert accounts. Lock the
-- same config row as the global update so a concurrent insert cannot miss it.
CREATE FUNCTION lite_init_training_sharing() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE enabled boolean;
BEGIN
    SELECT training_enabled INTO STRICT enabled FROM account_automation_config WHERE id=1 FOR SHARE;
    NEW.extra := coalesce(NEW.extra,'{}'::jsonb) ||
        jsonb_build_object('training_allowed',enabled,'privacy_mode','training_pending');
    RETURN NEW;
END;
$$;
CREATE TRIGGER lite_init_training_sharing BEFORE INSERT ON accounts FOR EACH ROW
 WHEN (NEW.platform='openai' AND NEW.type='oauth' AND NEW.parent_account_id IS NULL
       AND NEW.extra->'synthetic_ui_test' IS DISTINCT FROM 'true'::jsonb)
 EXECUTE FUNCTION lite_init_training_sharing();

CREATE INDEX accounts_lite_training_pending ON accounts(id)
 WHERE deleted_at IS NULL AND platform='openai' AND type='oauth' AND parent_account_id IS NULL
   AND extra->>'privacy_mode'='training_pending';
