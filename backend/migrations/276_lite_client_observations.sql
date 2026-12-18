-- Browser observations can be replayed after a network outage. Their IDs
-- deduplicate diagnostic messages only, independently of business commands.
ALTER TABLE lite_activity ADD COLUMN browser_event uuid UNIQUE;
