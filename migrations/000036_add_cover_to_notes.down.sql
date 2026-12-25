ALTER TABLE templates
    DROP COLUMN cover_position,
    DROP COLUMN cover_thumb_path,
    DROP COLUMN cover_path;
ALTER TABLE notes
    DROP COLUMN cover_position,
    DROP COLUMN cover_thumb_path,
    DROP COLUMN cover_path;
