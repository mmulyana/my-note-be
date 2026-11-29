ALTER TABLE notes ADD COLUMN content_json jsonb NULL;
ALTER TABLE notes ADD COLUMN content_version smallint NOT NULL DEFAULT 1;
