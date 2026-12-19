-- The first public Lite build seeded a group for each platform. This must run
-- after 253_default_group_platform_openai and before 254's single-group index.
-- Keep the OpenAI group ID, all links and all historical rows intact.
DO $$
BEGIN
    IF to_regclass('lite_one_group') IS NOT NULL OR
       NOT EXISTS (SELECT FROM groups WHERE deleted_at IS NULL
                   AND name='openai-default' AND platform='openai') THEN
        RETURN;
    END IF;

    UPDATE groups g SET deleted_at=now(), updated_at=now()
    WHERE g.deleted_at IS NULL AND g.platform <> 'openai'
      AND ((g.name='default' AND g.description='Default group' AND g.platform='anthropic')
        OR (g.description='Auto-created default group' AND (g.name,g.platform) IN (
            ('anthropic-default','anthropic'), ('gemini-default','gemini'),
            ('antigravity-default-1','antigravity'), ('antigravity-default-2','antigravity'),
            ('grok-default','grok'))))
      AND NOT EXISTS (SELECT FROM account_groups WHERE group_id=g.id)
      AND NOT EXISTS (SELECT FROM api_keys WHERE group_id=g.id AND deleted_at IS NULL)
      AND NOT EXISTS (SELECT FROM channel_groups WHERE group_id=g.id)
      AND NOT EXISTS (SELECT FROM user_subscriptions WHERE group_id=g.id)
      AND NOT EXISTS (SELECT FROM user_allowed_groups WHERE group_id=g.id)
      AND NOT EXISTS (SELECT FROM user_group_rate_multipliers WHERE group_id=g.id)
      AND NOT EXISTS (SELECT FROM groups WHERE fallback_group_id=g.id OR fallback_group_id_on_invalid_request=g.id);

    -- Keep the old installation usable if it needs manual consolidation.
    IF (SELECT count(*) FROM groups WHERE deleted_at IS NULL) > 1 OR
       (SELECT count(*) FROM api_keys WHERE deleted_at IS NULL) > 1 OR
       (SELECT count(*) FROM proxies WHERE deleted_at IS NULL) > 1 THEN
        RAISE EXCEPTION 'Lite requires one OpenAI group, at most one API key and at most one proxy. Back up and consolidate the old workspace before upgrading.';
    END IF;
END
$$;
