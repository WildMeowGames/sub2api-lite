-- Absolute per-process counters make a final flush and a new process in the
-- same wall-clock minute independent. A replay of either snapshot is harmless.
ALTER TABLE lite_account_load DROP CONSTRAINT lite_account_load_pkey,
    ADD COLUMN started_at timestamptz NOT NULL,
    ADD PRIMARY KEY(account_id,minute,started_at);
