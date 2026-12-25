package templates

import (
	"encoding/json"
	"strings"
	"time"

	"my-note-be/internal/modules/blocks"
	"my-note-be/internal/modules/notes"
	"my-note-be/internal/prosemirror"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Service struct {
	db    *gorm.DB
	notes *notes.Service
}

func NewService(db *gorm.DB) *Service {
	return &Service{db: db, notes: notes.NewService(db)}
}

func (s *Service) FindAll(userID uuid.UUID) ([]Template, error) {
	var rows []Template
	err := s.db.Select("id", "name", "created_at", "updated_at").
		Where("user_id = ?", userID).Order("created_at DESC").Find(&rows).Error
	return rows, err
}

func (s *Service) Remove(id, userID uuid.UUID) error {
	res := s.db.Where("id = ? AND user_id = ?", id, userID).Delete(&Template{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (s *Service) Create(userID uuid.UUID, in CreateTemplateInput) (*Template, error) {
	note, err := s.notes.FindOne(in.NoteID, userID)
	if err != nil {
		return nil, err
	}

	t := Template{
		UserID:         userID,
		Name:           strings.TrimSpace(in.Name),
		Content:        note.Content,
		CoverStyle:     note.CoverStyle,
		CoverPath:      note.CoverPath,
		CoverThumbPath: note.CoverThumbPath,
		CoverPosition:  note.CoverPosition,
	}
	if t.Name == "" {
		t.Name = note.Title
	}
	if t.Name == "" {
		t.Name = "Tanpa judul"
	}

	switch {
	case note.ContentVersion >= 3:
		doc, err := blocks.LoadDoc(s.db, note.ID)
		if err != nil {
			return nil, err
		}
		if t.ContentJSON, err = doc.Marshal(); err != nil {
			return nil, err
		}
	case len(note.ContentJSON) > 0:
		t.ContentJSON = note.ContentJSON
	}

	var links []notes.Link
	var atts []notes.Attachment
	if err := s.db.Where("note_id = ?", note.ID).Order("created_at").Find(&links).Error; err != nil {
		return nil, err
	}
	if err := s.db.Where("note_id = ?", note.ID).Order("created_at").Find(&atts).Error; err != nil {
		return nil, err
	}

	todos := make([]notes.TodoInput, 0, len(note.Todos))
	for _, td := range note.Todos {
		todos = append(todos, notes.TodoInput{
			ID: td.ID, Checked: td.Checked, Text: td.Text, Priority: td.Priority,
			Deadline: dateString(td.Deadline), Today: dateString(td.Today), Tags: tagsOf(td.Tags),
		})
	}
	labelNames := make([]string, 0, len(note.Labels))
	for _, l := range note.Labels {
		labelNames = append(labelNames, l.Name)
	}
	linkInputs := make([]notes.LinkInput, 0, len(links))
	for _, l := range links {
		linkInputs = append(linkInputs, notes.LinkInput{ID: l.ID, URL: l.URL, Title: l.Title, Description: l.Description, Image: l.Image, Favicon: l.Favicon, SiteName: l.SiteName})
	}
	attInputs := make([]notes.AttachmentInput, 0, len(atts))
	for _, a := range atts {
		attInputs = append(attInputs, notes.AttachmentInput{ID: a.ID, Path: a.Path, ThumbPath: a.ThumbPath, Mime: a.Mime, Size: a.Size, Width: a.Width, Height: a.Height})
	}

	if t.Todos, err = json.Marshal(todos); err != nil {
		return nil, err
	}
	if t.Labels, err = json.Marshal(labelNames); err != nil {
		return nil, err
	}
	if t.Links, err = json.Marshal(linkInputs); err != nil {
		return nil, err
	}
	if t.Attachments, err = json.Marshal(attInputs); err != nil {
		return nil, err
	}

	if err := s.db.Create(&t).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

// note: id todo, link, attachment, dan block dibuat ulang karena primary key-nya unik global
func (s *Service) Use(userID, templateID uuid.UUID, in UseTemplateInput) (*notes.Note, error) {
	var t Template
	if err := s.db.First(&t, "id = ? AND user_id = ?", templateID, userID).Error; err != nil {
		return nil, err
	}

	var todos []notes.TodoInput
	var labelNames []string
	var links []notes.LinkInput
	var atts []notes.AttachmentInput
	for raw, dst := range map[*json.RawMessage]any{&t.Todos: &todos, &t.Labels: &labelNames, &t.Links: &links, &t.Attachments: &atts} {
		if err := json.Unmarshal(*raw, dst); err != nil {
			return nil, err
		}
	}

	todoIDs := map[string]string{}
	attIDs := map[string]string{}

	create := notes.CreateNoteInput{
		ID:       in.ID,
		Content:  t.Content,
		FolderID: in.FolderID,
		ParentID: in.ParentID,
		Labels:   labelNames,
	}

	for _, td := range todos {
		newID := uuid.NewString()
		todoIDs[td.ID] = newID
		td.ID = newID
		create.TodoDiff.Added = append(create.TodoDiff.Added, td)
	}
	for _, l := range links {
		l.ID = uuid.NewString()
		create.LinkDiff.Added = append(create.LinkDiff.Added, l)
	}
	for _, a := range atts {
		newID := uuid.NewString()
		attIDs[a.ID] = newID
		a.ID = newID
		create.AttachmentDiff.Added = append(create.AttachmentDiff.Added, a)
	}

	if len(t.ContentJSON) > 0 {
		doc, err := prosemirror.Parse(t.ContentJSON)
		if err != nil {
			return nil, err
		}
		remapDoc(doc, todoIDs, attIDs)
		if create.ContentJSON, err = doc.Marshal(); err != nil {
			return nil, err
		}
	}

	note, err := s.notes.Create(userID, create)
	if err != nil {
		return nil, err
	}
	if t.CoverPath != "" || t.CoverStyle != note.CoverStyle {
		if err := s.db.Model(&notes.Note{}).Where("id = ?", note.ID).Updates(map[string]any{
			"cover_style":      t.CoverStyle,
			"cover_path":       t.CoverPath,
			"cover_thumb_path": t.CoverThumbPath,
			"cover_position":   t.CoverPosition,
		}).Error; err != nil {
			return nil, err
		}
		return s.notes.FindOne(note.ID, userID)
	}
	return note, nil
}

func remapDoc(n *prosemirror.Node, todoIDs, attIDs map[string]string) {
	delete(n.Attrs, "blockId")
	if n.Type == prosemirror.TypeTaskItem {
		if id, ok := todoIDs[n.TaskID()]; ok {
			n.Attrs["id"] = id
		}
	}
	if old, ok := n.Attrs["attachmentId"].(string); ok {
		if id, found := attIDs[old]; found {
			n.Attrs["attachmentId"] = id
		}
	}
	for _, c := range n.Content {
		remapDoc(c, todoIDs, attIDs)
	}
}

func dateString(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format("2006-01-02")
	return &s
}

func tagsOf(raw json.RawMessage) []string {
	var tags []string
	_ = json.Unmarshal(raw, &tags)
	return tags
}
