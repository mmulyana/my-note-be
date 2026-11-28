DROP INDEX IF EXISTS todos_parent_idx;
ALTER TABLE todos DROP COLUMN position;
ALTER TABLE todos DROP COLUMN parent_id;
