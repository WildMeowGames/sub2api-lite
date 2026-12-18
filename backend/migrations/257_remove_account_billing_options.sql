-- Lite uses the base model price for all accounts.
DROP TRIGGER IF EXISTS accounts_enforce_openai_long_context_billing_extra ON accounts;
DROP TRIGGER IF EXISTS accounts_propagate_openai_long_context_billing_extra ON accounts;
DROP FUNCTION IF EXISTS public.enforce_openai_long_context_billing_extra();
DROP FUNCTION IF EXISTS public.propagate_openai_long_context_billing_extra_to_shadows();

WITH obsolete AS (
    SELECT ARRAY[
        'openai_long_context_billing_enabled',
        'upstream_billing_probe',
        'upstream_billing_probe_enabled',
        'upstream_billing_rate_sync_enabled',
        'upstream_billing_group_sync_enabled'
    ]::text[] AS keys
)
UPDATE accounts
SET rate_multiplier = 1,
    extra = extra - obsolete.keys
FROM obsolete
WHERE rate_multiplier IS DISTINCT FROM 1 OR extra ?| obsolete.keys;

DELETE FROM settings WHERE key = 'upstream_billing_probe_settings';
