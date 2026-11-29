package todos

import (
	"strings"

	"my-note-be/internal/prosemirror"

	"gorm.io/gorm"
)

// SyncPlacement menyamakan parent_id dan position di tabel dengan struktur content_json, karena JSON adalah sumber utama note v2.
func SyncPlacement(tx *gorm.DB, noteID string, doc *prosemirror.Node) error {
	tree := doc.TaskTree()
	if len(tree) == 0 {
		return nil
	}

	rows := make([]string, 0, len(tree))
	args := []any{noteID}
	for _, p := range tree {
		rows = append(rows, "(?::text, ?::text, ?::int)")
		args = append(args, p.ID, p.ParentID, p.Position)
	}
	args = append(args, noteID)

	// parent yang belum punya row dianggap tidak ada, supaya FK tidak menggagalkan seluruh save
	return tx.Exec(`
		UPDATE todos t SET
			parent_id = (SELECT p.id FROM todos p WHERE p.id = v.parent_id AND p.note_id = ?),
			position  = v.position
		FROM (VALUES `+strings.Join(rows, ", ")+`) AS v(id, parent_id, position)
		WHERE t.id = v.id AND t.note_id = ?
	`, args...).Error
}
