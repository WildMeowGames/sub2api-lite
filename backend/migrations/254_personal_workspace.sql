-- A Lite database belongs to one local workspace.
UPDATE groups SET name = 'OpenAI', description = 'OpenAI'
WHERE name = 'openai-default' AND deleted_at IS NULL;

CREATE UNIQUE INDEX lite_one_group ON groups ((1)) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX lite_one_key ON api_keys ((1)) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX lite_one_proxy ON proxies ((1)) WHERE deleted_at IS NULL;

-- Cover imports, duplicate accounts, and OAuth creation in one place.
CREATE FUNCTION lite_assign_proxy() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.proxy_id := (SELECT id FROM proxies WHERE deleted_at IS NULL AND status = 'active');
    RETURN NEW;
END;
$$;
CREATE TRIGGER lite_account_proxy BEFORE INSERT OR UPDATE OF proxy_id ON accounts
FOR EACH ROW EXECUTE FUNCTION lite_assign_proxy();
