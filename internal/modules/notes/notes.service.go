package notes

import (
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"strings"
	"time"

	"my-note-be/internal/modules/blocks"
	"my-note-be/internal/modules/labels"
	"my-note-be/internal/modules/todos"
	"my-note-be/internal/prosemirror"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrInvalidContentJSON  = errors.New("contentJson must be a prosemirror doc")
	ErrContentJSONRequired = errors.New("this note uses a newer format, please refresh first")
)

var headingRe = regexp.MustCompile(`(?i)<h[1-3][^>]*>(.*?)</h[1-3]>`)
var tagRe = regexp.MustCompile(`<[^>]+>`)

type Service struct {
	db *gorm.DB
}

func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

func orderTodosByContent(db *gorm.DB) *gorm.DB {
	return db.
		// note v2: HTML-nya bisa stale setelah edit dari halaman Todos, jadi urutan diambil dari position
		Order(`CASE WHEN (SELECT content_version FROM notes WHERE notes.id = todos.note_id) >= 2 THEN todos.position
			ELSE NULLIF(strpos((SELECT content FROM notes WHERE notes.id = todos.note_id), 'data-id="' || todos.id || '"'), 0) END ASC NULLS LAST`).
		Order("todos.created_at ASC").
		Order("todos.id ASC")
}

func (s *Service) FindAll(userID uuid.UUID, labelID *uuid.UUID, folderID *uuid.UUID, hasFolder *bool, archived *bool, pinned *bool, hasTodo *bool, includeChildren bool, tf TodoFilter, search string, lastID string, limit int) ([]Note, error) {
	search = strings.TrimSpace(search)

	filters := func(db *gorm.DB) *gorm.DB {
		if !includeChildren {
			db = db.Where("notes.parent_id IS NULL")
		}
		if labelID != nil {
			db = db.Joins("JOIN note_labels nl ON nl.note_id = notes.id").
				Where("nl.label_id = ?", *labelID)
		}
		if folderID != nil {
			db = db.Where("notes.folder_id = ?", *folderID)
		} else {
			db = db.Where("(notes.folder_id IS NULL OR notes.folder_id NOT IN (SELECT id FROM folders WHERE isolated = true AND deleted_at IS NULL))")
		}
		if hasFolder != nil {
			if *hasFolder {
				db = db.Where("notes.folder_id IS NOT NULL")
			} else {
				db = db.Where("notes.folder_id IS NULL")
			}
		}
		if tf.hasFolderFilter() {
			switch {
			case len(tf.FolderIDs) > 0 && tf.NoFolder:
				db = db.Where("(notes.folder_id IN ? OR notes.folder_id IS NULL)", tf.FolderIDs)
			case len(tf.FolderIDs) > 0:
				db = db.Where("notes.folder_id IN ?", tf.FolderIDs)
			default:
				db = db.Where("notes.folder_id IS NULL")
			}
		}
		if archived != nil {
			db = db.Where("notes.archived = ?", *archived)
		} else if labelID == nil {
			db = db.Where("notes.archived = false")
		}
		if pinned != nil {
			db = db.Where("notes.pinned = ?", *pinned)
		}
		if hasTodo != nil {
			if *hasTodo {
				db = db.Where("notes.todo_total > 0")
			} else {
				db = db.Where("notes.todo_total = 0")
			}
		}
		if hasTodo != nil && *hasTodo {
			if exists := tf.existsSQL(); exists != "" {
				db = db.Where(exists)
			}
		}
		if search != "" {
			pattern := "%" + search + "%"
			// note: notes.text hanya berisi preview, jadi isi note v3 dicari lewat teks per block
			db = db.Where("notes.title ILIKE ? OR notes.text ILIKE ? OR EXISTS (SELECT 1 FROM blocks b WHERE b.note_id = notes.id AND b.text ILIKE ?)", pattern, pattern, pattern)
		}
		return db
	}

	dataQ := s.db.
		Select(listColumns).
		Preload("Labels").
		Preload("Folder").
		Where("notes.user_id = ?", userID).
		Scopes(filters)

	if hasTodo != nil && *hasTodo {
		dataQ = dataQ.Preload("Todos", tf.preloadScope)
	}

	var todoOrder string
	if hasTodo != nil && *hasTodo {
		todoOrder = tf.noteOrderSQL()
	}

	if todoOrder != "" {
		dataQ = dataQ.Order(todoOrder)
	} else if lastID != "" {
		// note: keyset from the last note the client holds; unknown lastID matches nothing
		dataQ = dataQ.Where(
			"(notes.position, notes.id) > (SELECT c.position, c.id FROM notes c WHERE c.id = ? AND c.user_id = ?)",
			lastID, userID,
		)
	}

	var notes []Note
	err := dataQ.
		Order("notes.position ASC").
		Order("notes.id ASC").
		Limit(limit).
		Find(&notes).Error

	return notes, err
}

func (s *Service) Counts(userID uuid.UUID) (CountsResponse, error) {
	var out CountsResponse
	err := s.db.Raw(`
		SELECT
			(SELECT COUNT(*) FROM notes WHERE user_id = @uid AND archived = false
				AND (folder_id IS NULL OR folder_id NOT IN (SELECT id FROM folders WHERE isolated = true AND deleted_at IS NULL))) AS notes,
			(SELECT COUNT(*) FROM notes WHERE user_id = @uid AND archived = true) AS archive,
			(SELECT COUNT(*) FROM todos t LEFT JOIN notes n ON n.id = t.note_id
				WHERE ((n.user_id = @uid AND n.archived = false) OR t.user_id = @uid) AND t.checked = false) AS todos,
			(SELECT COUNT(*) FROM labels WHERE user_id = @uid) AS labels
	`, sql.Named("uid", userID)).Scan(&out).Error
	if err != nil {
		return out, err
	}

	var rows []struct {
		FolderID uuid.UUID `gorm:"column:folder_id"`
		Total    int64     `gorm:"column:total"`
	}
	if err := s.db.Raw(`
		SELECT folder_id, COUNT(*) AS total
		FROM notes
		WHERE user_id = ? AND archived = false AND folder_id IS NOT NULL
		GROUP BY folder_id
	`, userID).Scan(&rows).Error; err != nil {
		return out, err
	}

	out.Folders = make(map[string]int64, len(rows))
	for _, r := range rows {
		out.Folders[r.FolderID.String()] = r.Total
	}
	return out, nil
}

func orderChildren(db *gorm.DB) *gorm.DB {
	return db.
		Select(listColumns).
		Order("notes.position ASC").
		Order("notes.id ASC")
}

func (s *Service) FindOne(id string, userID uuid.UUID) (*Note, error) {
	var note Note
	if err := s.db.
		Preload("Todos", orderTodosByContent).
		Preload("Labels").
		Preload("Folder").
		Preload("Parent", func(db *gorm.DB) *gorm.DB { return db.Select("id, title") }).
		Preload("Children", orderChildren).
		Preload("Children.Labels").
		Preload("Children.Folder").
		First(&note, "id = ? AND user_id = ?", id, userID).Error; err != nil {
		return nil, err
	}
	return &note, nil
}

func (s *Service) FindOneWithBlocks(id string, userID uuid.UUID) (*Note, []blocks.Block, bool, error) {
	if err := s.convertToBlocks(id, userID); err != nil {
		return nil, nil, false, err
	}
	note, err := s.FindOne(id, userID)
	if err != nil {
		return nil, nil, false, err
	}
	if note.ContentVersion < 3 {
		return note, nil, false, nil
	}
	rows, more, err := blocks.Page(s.db, id, nil, blocks.FirstPageSize)
	if err != nil {
		return nil, nil, false, err
	}
	return note, rows, more, nil
}

func (s *Service) convertToBlocks(id string, userID uuid.UUID) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var n Note
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id", "content_version", "content_json").
			First(&n, "id = ? AND user_id = ?", id, userID).Error
		if err != nil {
			return err
		}
		if n.ContentVersion != 2 || len(n.ContentJSON) == 0 {
			return nil
		}
		doc, err := prosemirror.Parse(n.ContentJSON)
		if err != nil {
			return err
		}
		if err := blocks.ReplaceFromDoc(tx, id, doc); err != nil {
			return err
		}
		return tx.Model(&Note{}).Where("id = ?", id).Update("content_version", 3).Error
	})
}

func (s *Service) Blocks(id string, userID uuid.UUID, after *float64, limit int) ([]blocks.Block, bool, error) {
	if err := s.db.Select("id").First(&Note{}, "id = ? AND user_id = ?", id, userID).Error; err != nil {
		return nil, false, err
	}
	return blocks.Page(s.db, id, after, limit)
}

func (s *Service) Create(userID uuid.UUID, in CreateNoteInput) (*Note, error) {
	note := Note{
		ID:             in.ID,
		UserID:         userID,
		Content:        in.Content,
		Title:          extractTitle(in.Content),
		ContentVersion: 1,
		FolderID:       in.FolderID,
		// note: negative epoch ms so new notes sort first (position ASC), matching the backfill in migration 23
		Position: -float64(time.Now().UnixMilli()),
	}

	var doc *prosemirror.Node
	if len(in.ContentJSON) > 0 {
		var err error
		doc, err = prosemirror.Parse(in.ContentJSON)
		if err != nil {
			return nil, ErrInvalidContentJSON
		}
		note.ContentJSON = in.ContentJSON
		note.ContentVersion = 2
		note.Title = doc.FirstHeading()
	}

	if in.ParentID != nil {
		parent, err := findParent(s.db, *in.ParentID, userID)
		if err != nil {
			return nil, err
		}
		note.ParentID = in.ParentID
		note.FolderID = parent.FolderID
		note.Archived = parent.Archived
		note.Secret = parent.Secret
	}

	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&note).Error; err != nil {
			return err
		}

		if err := syncLabels(tx, note.ID, userID, in.Labels); err != nil {
			return err
		}

		if err := applyTodoDiff(tx, note.ID, in.TodoDiff, doc); err != nil {
			return err
		}

		if err := applyLinkDiff(tx, note.ID, in.LinkDiff); err != nil {
			return err
		}
		if err := applyAttachmentDiff(tx, note.ID, in.AttachmentDiff); err != nil {
			return err
		}

		return tx.Exec(`
			UPDATE notes SET
				todo_total = (SELECT COUNT(*) FROM todos WHERE note_id = ?),
				todo_done  = (SELECT COUNT(*) FROM todos WHERE note_id = ? AND checked = true)
			WHERE id = ?
		`, note.ID, note.ID, note.ID).Error
	})
	if err != nil {
		return nil, err
	}
	return s.FindOne(note.ID, userID)
}

func (s *Service) Save(id string, userID uuid.UUID, in SaveNoteInput) (*Note, error) {
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var existing Note
		if err := tx.First(&existing, "id = ? AND user_id = ?", id, userID).Error; err != nil {
			return err
		}

		folderID := in.FolderID
		if existing.ParentID != nil {
			parent, err := findParent(tx, *existing.ParentID, userID)
			if err != nil {
				return err
			}
			folderID = parent.FolderID
		}

		noteUpdates := map[string]any{
			"content":   in.Content,
			"preview":   in.Preview,
			"title":     extractTitle(in.Content),
			"text":      tagRe.ReplaceAllString(in.Preview, ""),
			"folder_id": folderID,
		}
		var doc *prosemirror.Node
		switch {
		case in.BlockDiff != nil:
			// note: v2 baru pindah ke block lewat GET ?blocks=1; diff terhadap block yang basi akan menimpa isi note
			if existing.ContentVersion == 2 {
				return ErrContentJSONRequired
			}
			if err := blocks.ApplyDiff(tx, id, *in.BlockDiff); err != nil {
				return err
			}
			var err error
			doc, err = blocks.LoadDoc(tx, id)
			if err != nil {
				return err
			}
			delete(noteUpdates, "content")
			noteUpdates["content_version"] = 3
			noteUpdates["title"] = doc.FirstHeading()
		case existing.ContentVersion >= 3:
			// note: tab lama yang masih kirim JSON/HTML akan menimpa block
			return ErrContentJSONRequired
		case len(in.ContentJSON) > 0:
			var err error
			doc, err = prosemirror.Parse(in.ContentJSON)
			if err != nil {
				return ErrInvalidContentJSON
			}
			noteUpdates["content_json"] = string(in.ContentJSON)
			noteUpdates["content_version"] = 2
			noteUpdates["title"] = doc.FirstHeading()
		case existing.ContentVersion >= 2:
			// tab lama yang hanya mengirim HTML akan menimpa JSON dan meratakan nested todo
			return ErrContentJSONRequired
		}
		if in.Pinned != nil {
			noteUpdates["pinned"] = *in.Pinned
		}
		if in.Archived != nil {
			noteUpdates["archived"] = *in.Archived
		}
		if in.Secret != nil {
			noteUpdates["secret"] = *in.Secret
		}
		if in.CoverStyle != nil && validCoverStyles[*in.CoverStyle] {
			noteUpdates["cover_style"] = *in.CoverStyle
		}
		if err := tx.Model(&Note{}).Where("id = ?", id).Updates(noteUpdates).Error; err != nil {
			return err
		}

		inherited := map[string]any{}
		if !sameUUID(existing.FolderID, folderID) {
			inherited["folder_id"] = folderID
		}
		if in.Archived != nil && *in.Archived != existing.Archived {
			inherited["archived"] = *in.Archived
		}
		if in.Secret != nil && *in.Secret != existing.Secret {
			inherited["secret"] = *in.Secret
		}
		if err := cascadeToDescendants(tx, id, inherited); err != nil {
			return err
		}

		if err := syncLabels(tx, id, userID, in.Labels); err != nil {
			return err
		}

		if err := applyTodoDiff(tx, id, in.TodoDiff, doc); err != nil {
			return err
		}

		if err := applyLinkDiff(tx, id, in.LinkDiff); err != nil {
			return err
		}
		if err := applyAttachmentDiff(tx, id, in.AttachmentDiff); err != nil {
			return err
		}

		return tx.Exec(`
			UPDATE notes SET
				todo_total = (SELECT COUNT(*) FROM todos WHERE note_id = ?),
				todo_done  = (SELECT COUNT(*) FROM todos WHERE note_id = ? AND checked = true)
			WHERE id = ?
		`, id, id, id).Error
	})
	if err != nil {
		return nil, err
	}
	return s.FindOne(id, userID)
}

func (s *Service) Remove(id string, userID uuid.UUID) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var labelIDs []string
		if err := tx.Table("note_labels").Where("note_id = ?", id).Pluck("label_id", &labelIDs).Error; err != nil {
			return err
		}

		res := tx.Where("id = ? AND user_id = ?", id, userID).Delete(&Note{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return labels.DeleteUnused(tx, userID, labelIDs)
	})
}

// Placement disinkronkan sebelum hapus: parent_id ON DELETE CASCADE akan ikut menghapus child yang masih ada di JSON
// kalau parent-nya dihapus dalam save yang sama.
func applyTodoDiff(tx *gorm.DB, noteID string, diff TodoDiff, doc *prosemirror.Node) error {
	for _, a := range diff.Added {
		p := a.Priority
		if p == "" {
			p = PriorityNone
		}
		todo := Todo{
			ID:       a.ID,
			NoteID:   noteID,
			Text:     a.Text,
			Checked:  a.Checked,
			Deadline: parseDate(a.Deadline),
			Today:    parseDate(a.Today),
			Priority: p,
			Tags:     marshalTags(a.Tags),
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{"text", "checked", "deadline", "today", "priority", "tags", "updated_at"}),
		}).Create(&todo).Error; err != nil {
			return err
		}
	}

	for _, u := range diff.Updated {
		fields := buildUpdateMap(u.Fields)
		if len(fields) == 0 {
			continue
		}
		fields["updated_at"] = gorm.Expr("now()")
		if err := tx.Model(&Todo{}).Where("id = ? AND note_id = ?", u.ID, noteID).Updates(fields).Error; err != nil {
			return err
		}
	}

	if doc != nil {
		if err := todos.SyncPlacement(tx, noteID, doc); err != nil {
			return err
		}
	}

	if len(diff.Removed) > 0 {
		if err := tx.Where("id IN ? AND note_id = ?", diff.Removed, noteID).Delete(&Todo{}).Error; err != nil {
			return err
		}
	}
	return nil
}

// note: nil names = request did not carry labels, leave the note's labels untouched; empty = clear them all
func syncLabels(tx *gorm.DB, noteID string, userID uuid.UUID, names []string) error {
	if names == nil {
		return nil
	}

	wanted, err := labels.ResolveByNames(tx, userID, names)
	if err != nil {
		return err
	}
	keep := make(map[string]bool, len(wanted))
	for _, label := range wanted {
		keep[label.ID.String()] = true
	}

	var current []string
	if err := tx.Table("note_labels").Where("note_id = ?", noteID).Pluck("label_id", &current).Error; err != nil {
		return err
	}
	var stale []string
	for _, id := range current {
		if !keep[id] {
			stale = append(stale, id)
		}
	}

	if len(stale) > 0 {
		if err := tx.Exec("DELETE FROM note_labels WHERE note_id = ? AND label_id IN ?", noteID, stale).Error; err != nil {
			return err
		}
		if err := labels.DeleteUnused(tx, userID, stale); err != nil {
			return err
		}
	}

	for _, label := range wanted {
		if err := tx.Exec(
			"INSERT INTO note_labels (note_id, label_id) VALUES (?, ?) ON CONFLICT DO NOTHING",
			noteID, label.ID,
		).Error; err != nil {
			return err
		}
	}

	return nil
}

// applyLinkDiff nulis perubahan link di dalam transaksi note-nya, biar note dan link-nya nggak pernah beda isi
func applyLinkDiff(tx *gorm.DB, noteID string, diff LinkDiff) error {
	if len(diff.Removed) > 0 {
		if err := tx.Where("id IN ? AND note_id = ?", diff.Removed, noteID).
			Delete(&Link{}).Error; err != nil {
			return err
		}
	}

	for _, a := range diff.Added {
		link := Link{
			ID:          a.ID,
			NoteID:      noteID,
			URL:         a.URL,
			Title:       a.Title,
			Description: a.Description,
			Image:       a.Image,
			Favicon:     a.Favicon,
			SiteName:    a.SiteName,
		}
		// row "added" bisa udah ada: card kesimpen pas masih loading, lalu kesimpen lagi pas metadata-nya dateng
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"url", "title", "description", "image", "favicon", "site_name", "updated_at",
			}),
		}).Create(&link).Error; err != nil {
			return err
		}
	}

	for _, u := range diff.Updated {
		fields := buildLinkUpdateMap(u.Fields)
		if len(fields) == 0 {
			continue
		}
		fields["updated_at"] = gorm.Expr("now()")
		if err := tx.Model(&Link{}).
			Where("id = ? AND note_id = ?", u.ID, noteID).
			Updates(fields).Error; err != nil {
			return err
		}
	}

	return nil
}

// note: hanya path hasil /uploads notes yang boleh jadi attachment, biar client nggak bisa nyimpen path sembarang
var attachmentPathRe = regexp.MustCompile(`^/uploads/notes/[A-Za-z0-9_-]+\.(jpg|jpeg|png|webp)$`)

// note: full = gambar utuh + judul, banner = potongan + judul, overlay = judul di atas gambar
var validCoverStyles = map[string]bool{"full": true, "banner": true, "overlay": true}

const coverSQL = "COALESCE((SELECT a.thumb_path FROM attachments a WHERE a.note_id = notes.id AND a.is_cover LIMIT 1), '') AS cover"

const childCountSQL = "(SELECT COUNT(*) FROM notes c WHERE c.parent_id = notes.id) AS child_count"

const listColumns = "notes.id, notes.parent_id, notes.title, notes.preview, notes.folder_id, notes.pinned, notes.secret, notes.archived, notes.todo_total, notes.todo_done, notes.updated_at, notes.cover_style, " + coverSQL + ", " + childCountSQL

func applyAttachmentDiff(tx *gorm.DB, noteID string, diff AttachmentDiff) error {
	if len(diff.Removed) > 0 {
		if err := tx.Where("id IN ? AND note_id = ?", diff.Removed, noteID).
			Delete(&Attachment{}).Error; err != nil {
			return err
		}
	}

	for _, a := range diff.Added {
		if a.ID == "" || !attachmentPathRe.MatchString(a.Path) {
			continue
		}
		thumb := a.ThumbPath
		if !attachmentPathRe.MatchString(thumb) {
			thumb = ""
		}
		att := Attachment{
			ID:        a.ID,
			NoteID:    noteID,
			Path:      a.Path,
			ThumbPath: thumb,
			Mime:      a.Mime,
			Size:      a.Size,
			Width:     a.Width,
			Height:    a.Height,
		}
		// note: autosave bisa ngirim id yang sama dua kali
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&att).Error; err != nil {
			return err
		}
	}

	if len(diff.Cover) == 0 {
		return nil
	}
	if err := tx.Model(&Attachment{}).Where("note_id = ?", noteID).Update("is_cover", false).Error; err != nil {
		return err
	}
	var coverID *string
	if err := json.Unmarshal(diff.Cover, &coverID); err != nil || coverID == nil {
		return nil
	}
	return tx.Model(&Attachment{}).
		Where("id = ? AND note_id = ? AND thumb_path <> ''", *coverID, noteID).
		Update("is_cover", true).Error
}

var linkColumns = map[string]string{
	"url":         "url",
	"title":       "title",
	"description": "description",
	"image":       "image",
	"favicon":     "favicon",
	"siteName":    "site_name",
}

// cuma field yang dikenal yang lolos, biar key asing nggak bisa nyasar jadi nama kolom di UPDATE
func buildLinkUpdateMap(fields map[string]json.RawMessage) map[string]any {
	out := map[string]any{}
	for key, column := range linkColumns {
		raw, ok := fields[key]
		if !ok {
			continue
		}
		var v string
		if json.Unmarshal(raw, &v) == nil {
			out[column] = v
		}
	}
	return out
}

func buildUpdateMap(fields map[string]json.RawMessage) map[string]any {
	out := map[string]any{}

	if raw, ok := fields["checked"]; ok {
		var v bool
		if json.Unmarshal(raw, &v) == nil {
			out["checked"] = v
		}
	}
	if raw, ok := fields["text"]; ok {
		var v string
		if json.Unmarshal(raw, &v) == nil {
			out["text"] = v
		}
	}
	if raw, ok := fields["deadline"]; ok {
		if string(raw) == "null" {
			out["deadline"] = nil
		} else {
			var ds string
			if json.Unmarshal(raw, &ds) == nil {
				if t, err := time.Parse("2006-01-02", ds); err == nil {
					out["deadline"] = t
				}
			}
		}
	}
	if raw, ok := fields["today"]; ok {
		if string(raw) == "null" {
			out["today"] = nil
		} else {
			var ds string
			if json.Unmarshal(raw, &ds) == nil {
				if t, err := time.Parse("2006-01-02", ds); err == nil {
					out["today"] = t
				}
			}
		}
	}
	if raw, ok := fields["tags"]; ok {
		var tags []string
		if json.Unmarshal(raw, &tags) == nil {
			out["tags"] = marshalTags(tags)
		}
	}
	if raw, ok := fields["priority"]; ok {
		var v string
		if json.Unmarshal(raw, &v) == nil {
			if v == "" {
				v = string(PriorityNone)
			}
			out["priority"] = v
		}
	}

	return out
}

func marshalTags(tags []string) json.RawMessage {
	raw, err := json.Marshal(labels.NormalizeTags(tags))
	if err != nil {
		return json.RawMessage(`[]`)
	}
	return raw
}

func parseDate(s *string) *time.Time {
	if s == nil || *s == "" {
		return nil
	}
	t, err := time.Parse("2006-01-02", *s)
	if err != nil {
		return nil
	}
	return &t
}

func extractTitle(content string) string {
	m := headingRe.FindStringSubmatch(content)
	if len(m) < 2 {
		return ""
	}
	return strings.TrimSpace(tagRe.ReplaceAllString(m[1], ""))
}

var ErrInvalidMove = errors.New("prevId or nextId required and must be other notes")

func (s *Service) neighborPosition(userID uuid.UUID, id string) (float64, error) {
	var n Note
	if err := s.db.Select("position").First(&n, "id = ? AND user_id = ?", id, userID).Error; err != nil {
		return 0, err
	}
	return n.Position, nil
}

// Move re-slots one note between two neighbors (fractional indexing), so a reorder is a single-row update.
func (s *Service) Move(id string, userID uuid.UUID, in MoveNoteInput) error {
	if (in.PrevID == nil && in.NextID == nil) || (in.PrevID != nil && *in.PrevID == id) || (in.NextID != nil && *in.NextID == id) {
		return ErrInvalidMove
	}
	if err := s.db.Select("id").First(&Note{}, "id = ? AND user_id = ?", id, userID).Error; err != nil {
		return err
	}

	var pos float64
	switch {
	case in.PrevID != nil && in.NextID != nil:
		prev, err := s.neighborPosition(userID, *in.PrevID)
		if err != nil {
			return err
		}
		next, err := s.neighborPosition(userID, *in.NextID)
		if err != nil {
			return err
		}
		pos = (prev + next) / 2
	case in.PrevID != nil:
		prev, err := s.neighborPosition(userID, *in.PrevID)
		if err != nil {
			return err
		}
		pos = prev + 1
	default:
		next, err := s.neighborPosition(userID, *in.NextID)
		if err != nil {
			return err
		}
		pos = next - 1
	}

	return s.db.Exec("UPDATE notes SET position = ? WHERE id = ? AND user_id = ?", pos, id, userID).Error
}

// SetFlags updates only pinned/archived/secret; content, preview, folder and labels stay untouched.
func (s *Service) SetFlags(id string, userID uuid.UUID, in FlagsNoteInput) error {
	updates := map[string]any{}
	if in.Pinned != nil {
		updates["pinned"] = *in.Pinned
	}
	if in.Archived != nil {
		updates["archived"] = *in.Archived
	}
	if in.Secret != nil {
		updates["secret"] = *in.Secret
	}
	if in.CoverStyle != nil && validCoverStyles[*in.CoverStyle] {
		updates["cover_style"] = *in.CoverStyle
	}
	if len(updates) == 0 {
		return ErrInvalidMove
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&Note{}).Where("id = ? AND user_id = ?", id, userID).Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}

		inherited := map[string]any{}
		if in.Archived != nil {
			inherited["archived"] = *in.Archived
		}
		if in.Secret != nil {
			inherited["secret"] = *in.Secret
		}
		return cascadeToDescendants(tx, id, inherited)
	})
}

var ErrInvalidParent = errors.New("parent must be another note of the same user and not one of its own descendants")

func (s *Service) SetParent(id string, userID uuid.UUID, parentID *string) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Select("id").First(&Note{}, "id = ? AND user_id = ?", id, userID).Error; err != nil {
			return err
		}
		if parentID == nil {
			return tx.Model(&Note{}).Where("id = ?", id).Update("parent_id", nil).Error
		}
		if *parentID == id {
			return ErrInvalidParent
		}

		parent, err := findParent(tx, *parentID, userID)
		if err != nil {
			return err
		}

		var loop bool
		if err := tx.Raw(
			"SELECT EXISTS (WITH RECURSIVE d AS (SELECT id FROM notes WHERE parent_id = ? UNION SELECT n.id FROM notes n JOIN d ON n.parent_id = d.id) SELECT 1 FROM d WHERE id = ?)",
			id, *parentID,
		).Scan(&loop).Error; err != nil {
			return err
		}
		if loop {
			return ErrInvalidParent
		}

		inherited := map[string]any{
			"folder_id": parent.FolderID,
			"archived":  parent.Archived,
			"secret":    parent.Secret,
		}
		own := map[string]any{"parent_id": *parentID}
		maps.Copy(own, inherited)
		if err := tx.Model(&Note{}).Where("id = ?", id).Updates(own).Error; err != nil {
			return err
		}
		return cascadeToDescendants(tx, id, inherited)
	})
}

func findParent(tx *gorm.DB, parentID string, userID uuid.UUID) (*Note, error) {
	var parent Note
	if err := tx.First(&parent, "id = ? AND user_id = ?", parentID, userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrInvalidParent
		}
		return nil, err
	}
	return &parent, nil
}

func cascadeToDescendants(tx *gorm.DB, id string, updates map[string]any) error {
	if len(updates) == 0 {
		return nil
	}
	return tx.Model(&Note{}).
		Where("id IN (WITH RECURSIVE d AS (SELECT id FROM notes WHERE parent_id = ? UNION SELECT n.id FROM notes n JOIN d ON n.parent_id = d.id) SELECT id FROM d)", id).
		Updates(updates).Error
}

func sameUUID(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (s *Service) SetFolder(userID uuid.UUID, in SetFolderInput) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		if in.FolderID != nil {
			var count int64
			if err := tx.Table("folders").Where("id = ? AND user_id = ?", *in.FolderID, userID).Count(&count).Error; err != nil {
				return err
			}
			if count == 0 {
				return gorm.ErrRecordNotFound
			}
		}

		var roots []string
		if err := tx.Model(&Note{}).
			Where("id IN ? AND user_id = ? AND parent_id IS NULL", in.IDs, userID).
			Pluck("id", &roots).Error; err != nil {
			return err
		}

		updates := map[string]any{"folder_id": in.FolderID}
		for _, id := range roots {
			if err := tx.Model(&Note{}).Where("id = ?", id).Updates(updates).Error; err != nil {
				return err
			}
			if err := cascadeToDescendants(tx, id, updates); err != nil {
				return err
			}
		}
		return nil
	})
}
