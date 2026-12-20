-- todo tanpa note: pemiliknya dicatat langsung di todos.user_id (todo milik note tetap lewat notes.user_id)
ALTER TABLE todos ALTER COLUMN note_id DROP NOT NULL;
ALTER TABLE todos ADD COLUMN user_id uuid NULL REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE todos ADD CONSTRAINT todos_owner_check CHECK (note_id IS NOT NULL OR user_id IS NOT NULL);
CREATE INDEX todos_user_id_idx ON todos (user_id) WHERE user_id IS NOT NULL;
