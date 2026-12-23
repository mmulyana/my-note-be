-- note: template adalah snapshot, sengaja tanpa FK ke notes supaya note asal bebas diubah atau dihapus
CREATE TABLE templates (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name        varchar(200) NOT NULL,
    content     text NOT NULL DEFAULT '',
    content_json jsonb,
    cover_style text NOT NULL DEFAULT 'banner',
    todos       jsonb NOT NULL DEFAULT '[]',
    labels      jsonb NOT NULL DEFAULT '[]',
    links       jsonb NOT NULL DEFAULT '[]',
    attachments jsonb NOT NULL DEFAULT '[]',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX templates_user_created_idx ON templates (user_id, created_at DESC);
