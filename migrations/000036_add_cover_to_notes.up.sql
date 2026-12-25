ALTER TABLE notes
    ADD COLUMN cover_path       text NOT NULL DEFAULT '',
    ADD COLUMN cover_thumb_path text NOT NULL DEFAULT '',
    ADD COLUMN cover_position   smallint NOT NULL DEFAULT 50 CHECK (cover_position BETWEEN 0 AND 100);

UPDATE notes n
SET cover_path = a.path, cover_thumb_path = a.thumb_path
FROM attachments a
WHERE a.note_id = n.id AND a.is_cover AND a.thumb_path <> '';

ALTER TABLE templates
    ADD COLUMN cover_path       text NOT NULL DEFAULT '',
    ADD COLUMN cover_thumb_path text NOT NULL DEFAULT '',
    ADD COLUMN cover_position   smallint NOT NULL DEFAULT 50 CHECK (cover_position BETWEEN 0 AND 100);

UPDATE templates t
SET cover_path = c.path, cover_thumb_path = c.thumb_path
FROM (
    SELECT src.id, a ->> 'path' AS path, a ->> 'thumbPath' AS thumb_path
    FROM templates src
    CROSS JOIN LATERAL jsonb_array_elements(src.attachments) AS a
    WHERE a ->> 'isCover' = 'true' AND COALESCE(a ->> 'thumbPath', '') <> ''
) c
WHERE c.id = t.id;

-- note: attachments.is_cover sengaja belum dihapus supaya server versi lama tetap jalan selama deploy
