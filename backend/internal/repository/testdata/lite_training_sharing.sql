-- Synthetic records stay inside this transaction and cannot reach the worker.
BEGIN;
DO $$
DECLARE
    opt_in boolean;
    original_automation jsonb;
    saved jsonb;
BEGIN
    SELECT to_jsonb(c)-'training_enabled' INTO STRICT original_automation
    FROM account_automation_config c WHERE id=1;
    FOREACH opt_in IN ARRAY ARRAY[true,false] LOOP
        UPDATE account_automation_config SET training_enabled=opt_in WHERE id=1;
        INSERT INTO accounts(name,platform,type,extra)
        VALUES ('Test import','openai','oauth',jsonb_build_object(
            'training_allowed', NOT opt_in, 'privacy_mode','training_on', 'note','keep'))
        RETURNING extra INTO saved;
        ASSERT saved->'training_allowed'=to_jsonb(opt_in);
        ASSERT saved->>'privacy_mode'='training_pending';
        ASSERT saved->>'note'='keep';

        INSERT INTO accounts(name,platform,type,extra)
        VALUES ('Test API key','openai','apikey','{}') RETURNING extra INTO saved;
        ASSERT NOT (saved ? 'training_allowed' OR saved ? 'privacy_mode');

        INSERT INTO accounts(name,platform,type,extra)
        VALUES ('Test synthetic','openai','oauth','{"synthetic_ui_test":true}') RETURNING extra INTO saved;
        ASSERT NOT (saved ? 'training_allowed' OR saved ? 'privacy_mode');
    END LOOP;
    ASSERT (SELECT to_jsonb(c)-'training_enabled'=original_automation
            FROM account_automation_config c WHERE id=1);
END $$;
ROLLBACK;
