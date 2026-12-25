CREATE TABLE collections (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       varchar(120) NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX collections_user_created_idx ON collections (user_id, created_at DESC);

-- note: collection_id NULL berarti belum dikelompokkan, jadi menghapus koleksi tidak ikut menghapus isinya
CREATE TABLE collection_items (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    collection_id uuid NULL REFERENCES collections(id) ON DELETE SET NULL,
    type          varchar(16) NOT NULL,
    url           text NOT NULL DEFAULT '',
    title         text NOT NULL DEFAULT '',
    description   text NOT NULL DEFAULT '',
    image         text NOT NULL DEFAULT '',
    favicon       text NOT NULL DEFAULT '',
    site_name     text NOT NULL DEFAULT '',
    path          text NOT NULL DEFAULT '',
    thumb_path    text NOT NULL DEFAULT '',
    mime          text NOT NULL DEFAULT '',
    size          bigint NOT NULL DEFAULT 0,
    width         integer NOT NULL DEFAULT 0,
    height        integer NOT NULL DEFAULT 0,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX collection_items_list_idx ON collection_items (user_id, collection_id, created_at DESC, id DESC);
CREATE INDEX collection_items_collection_idx ON collection_items (collection_id);
