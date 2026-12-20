CREATE TABLE blocks (
    id         text PRIMARY KEY,
    note_id    text NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
    type       text NOT NULL,
    attributes jsonb NOT NULL DEFAULT '{}',
    content    jsonb NOT NULL DEFAULT '[]',
    position   double precision NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- note: keyset pagination by (position, id) reads GET detail page by page without OFFSET
CREATE INDEX blocks_note_position_idx ON blocks (note_id, position, id);

-- note: one row per top-level node of content_json. Notes still on content_version 1 have no
-- JSON to split; they get their blocks when the editor opens them and saves for the first time.
INSERT INTO blocks (id, note_id, type, attributes, content, position)
SELECT
    COALESCE(NULLIF(b.node #>> '{attrs,blockId}', ''), gen_random_uuid()::text),
    n.id,
    b.node ->> 'type',
    COALESCE(b.node -> 'attrs', '{}'::jsonb) - 'blockId',
    COALESCE(b.node -> 'content', '[]'::jsonb),
    b.ord
FROM notes n
CROSS JOIN LATERAL jsonb_array_elements(n.content_json -> 'content') WITH ORDINALITY AS b(node, ord)
WHERE n.content_json IS NOT NULL
  AND jsonb_typeof(n.content_json -> 'content') = 'array';
