ALTER TABLE groups ALTER COLUMN platform SET DEFAULT 'openai';

-- Reuse the initial seed as the OpenAI group on a fresh installation.
UPDATE groups
SET name = 'openai-default', platform = 'openai',
    description = 'Auto-created default group', sort_order = -1
WHERE name = 'default' AND description = 'Default group'
  AND deleted_at IS NULL
  AND (SELECT COUNT(*) FROM groups) = 1
  AND NOT EXISTS (SELECT 1 FROM account_groups)
  AND NOT EXISTS (SELECT 1 FROM api_keys);
