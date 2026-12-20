package todos

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"time"

	"my-note-be/internal/modules/blocks"
	"my-note-be/internal/modules/labels"
	"my-note-be/internal/prosemirror"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Service struct {
	db *gorm.DB
}

func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

func (s *Service) FindOne(id string, userID uuid.UUID) (*Todo, error) {
	var t Todo
	err := s.db.
		Joins("LEFT JOIN notes ON notes.id = todos.note_id").
		Where("todos.id = ? AND (notes.user_id = ? OR todos.user_id = ?)", id, userID, userID).
		First(&t).Error
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Service) Create(userID uuid.UUID, in TodoInput) (*Todo, error) {
	if in.NoteID == "" {
		return s.createStandalone(userID, in)
	}

	var count int64
	if err := s.db.Table("notes").Where("id = ? AND user_id = ?", in.NoteID, userID).Count(&count).Error; err != nil {
		return nil, err
	}
	if count == 0 {
		return nil, gorm.ErrRecordNotFound
	}

	p := in.Priority
	if p == "" {
		p = PriorityNone
	}
	t := Todo{
		ID:       in.ID,
		NoteID:   &in.NoteID,
		Text:     in.Text,
		Checked:  in.Checked,
		Deadline: parseDate(in.Deadline),
		Today:    parseDate(in.Today),
		Priority: p,
		Tags:     marshalTags(in.Tags),
	}

	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&t).Error; err != nil {
			return err
		}

		row, err := loadNoteContent(tx, in.NoteID)
		if err != nil {
			return err
		}

		liHTML := buildTodoLi(t.ID, in.Text, in.Checked, in.Deadline, p)
		noteUpdates := map[string]any{
			"preview":    insertTodoLi(row.Preview, in.LastTodoID, liHTML),
			"todo_total": gorm.Expr("(SELECT COUNT(*) FROM todos WHERE note_id = ?)", in.NoteID),
			"todo_done":  gorm.Expr("(SELECT COUNT(*) FROM todos WHERE note_id = ? AND checked = true)", in.NoteID),
		}

		if row.isBlocks() {
			doc, err := blocks.LoadDoc(tx, in.NoteID)
			if err != nil {
				return err
			}
			afterID := ""
			if in.LastTodoID != nil {
				afterID = *in.LastTodoID
			}
			doc.InsertTask(afterID, newTask(t, in, p))
			if err := blocks.PersistDoc(tx, in.NoteID, doc); err != nil {
				return err
			}
			if err := tx.Table("notes").Where("id = ?", in.NoteID).Updates(noteUpdates).Error; err != nil {
				return err
			}
			return SyncPlacement(tx, in.NoteID, doc)
		}

		if row.isV2() {
			doc, err := prosemirror.Parse(row.ContentJSON)
			if err != nil {
				return err
			}
			afterID := ""
			if in.LastTodoID != nil {
				afterID = *in.LastTodoID
			}
			doc.InsertTask(afterID, newTask(t, in, p))
			if err := writeContentJSON(noteUpdates, doc); err != nil {
				return err
			}
			if err := tx.Table("notes").Where("id = ?", in.NoteID).Updates(noteUpdates).Error; err != nil {
				return err
			}
			return SyncPlacement(tx, in.NoteID, doc)
		}

		noteUpdates["content"] = insertTodoLi(row.Content, in.LastTodoID, liHTML)
		return tx.Table("notes").Where("id = ?", in.NoteID).Updates(noteUpdates).Error
	})
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func newTask(t Todo, in TodoInput, p Priority) *prosemirror.Node {
	task := prosemirror.NewTask(t.ID, in.Text, in.Checked, in.Deadline, in.Today, priorityAttr(p))
	task.SetAttr("tags", unmarshalTags(t.Tags))
	return task
}

func (s *Service) createStandalone(userID uuid.UUID, in TodoInput) (*Todo, error) {
	p := in.Priority
	if p == "" {
		p = PriorityNone
	}
	t := Todo{
		ID:       in.ID,
		UserID:   &userID,
		Text:     in.Text,
		Checked:  in.Checked,
		Deadline: parseDate(in.Deadline),
		Today:    parseDate(in.Today),
		Priority: p,
		Tags:     marshalTags(in.Tags),
	}
	if err := s.db.Create(&t).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

// buildTodoLi renders the taskItem <li> for a todo, matching the editor's
// expected shape so the frontend can parse it back into a todo node.
func buildTodoLi(id, text string, checked bool, deadline *string, priority Priority) string {
	checkedAttr := "false"
	inputCheckedAttr := ""
	if checked {
		checkedAttr = "true"
		inputCheckedAttr = ` checked="checked"`
	}
	deadlineAttr := ""
	if deadline != nil && *deadline != "" {
		deadlineAttr = fmt.Sprintf(` data-deadline="%s"`, html.EscapeString(*deadline))
	}
	priorityAttr := ""
	if priority != "" && priority != PriorityNone {
		priorityAttr = fmt.Sprintf(` data-priority="%s"`, html.EscapeString(string(priority)))
	}
	return fmt.Sprintf(
		`<li data-checked="%s" data-id="%s"%s%s data-type="taskItem"><label><input type="checkbox"%s><span></span></label><div><p>%s</p></div></li>`,
		checkedAttr,
		html.EscapeString(id),
		deadlineAttr,
		priorityAttr,
		inputCheckedAttr,
		html.EscapeString(text),
	)
}

// insertTodoLi places liHTML into content without touching anything else.
// Priority:
//  1. If lastTodoID is given and found, insert directly after that <li>.
//  2. Else append into the last existing <ul data-type="taskList">.
//  3. Else create a new <ul data-type="taskList"> at the end of content.
func insertTodoLi(content string, lastTodoID *string, liHTML string) string {
	if lastTodoID != nil && *lastTodoID != "" {
		pattern := fmt.Sprintf(`<li[^>]*\sdata-id="%s"[^>]*>.*?</li>`, regexp.QuoteMeta(*lastTodoID))
		re := regexp.MustCompile(pattern)
		if loc := re.FindStringIndex(content); loc != nil {
			return content[:loc[1]] + liHTML + content[loc[1]:]
		}
	}

	taskListRe := regexp.MustCompile(`<ul data-type="taskList"[^>]*>[\s\S]*?</ul>`)
	if matches := taskListRe.FindAllStringIndex(content, -1); len(matches) > 0 {
		last := matches[len(matches)-1]
		closeIdx := last[1] - len("</ul>")
		return content[:closeIdx] + liHTML + content[closeIdx:]
	}

	return content + `<ul data-type="taskList">` + liHTML + `</ul>`
}

func (s *Service) Update(id string, userID uuid.UUID, in TodoUpdateInput) (*Todo, error) {
	t, err := s.FindOne(id, userID)
	if err != nil {
		return nil, err
	}

	fields := map[string]any{}
	if in.Text != nil {
		fields["text"] = *in.Text
	}
	if in.Checked != nil {
		fields["checked"] = *in.Checked
	}
	if in.Deadline.Present {
		fields["deadline"] = parseDate(in.Deadline.Value)
	}
	if in.Today.Present {
		fields["today"] = parseDate(in.Today.Value)
	}
	if in.Priority != nil {
		priority := *in.Priority
		if priority == "" {
			priority = PriorityNone
		}
		fields["priority"] = priority
	}
	if in.Tags != nil {
		fields["tags"] = marshalTags(*in.Tags)
	}
	if len(fields) == 0 {
		return t, nil
	}

	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(t).Updates(fields).Error; err != nil {
			return err
		}
		if t.NoteID == nil {
			return nil
		}
		noteID := *t.NoteID

		row, err := loadNoteContent(tx, noteID)
		if err != nil {
			return err
		}

		noteUpdates := map[string]any{}
		if in.Text != nil || in.Checked != nil {
			noteUpdates["preview"] = patchNoteContent(row.Preview, id, in.Checked, in.Text)
		}
		if in.Checked != nil {
			noteUpdates["todo_done"] = gorm.Expr(
				"(SELECT COUNT(*) FROM todos WHERE note_id = ? AND checked = true)", noteID,
			)
		}

		// semua field ikut ditulis ke dokumen: editor menyimpan ulang dari dokumen, jadi field yang terlewat akan dikembalikan ke nilai lama
		applyFields := func(node *prosemirror.Node) {
			if in.Checked != nil {
				node.SetAttr("checked", *in.Checked)
			}
			if in.Text != nil {
				node.SetTaskText(*in.Text)
			}
			if in.Deadline.Present {
				node.SetAttr("deadline", nullableDate(in.Deadline.Value))
			}
			if in.Today.Present {
				node.SetAttr("today", nullableDate(in.Today.Value))
			}
			if in.Priority != nil {
				node.SetAttr("priority", priorityAttr(*in.Priority))
			}
			if in.Tags != nil {
				node.SetAttr("tags", labels.NormalizeTags(*in.Tags))
			}
		}

		if row.isBlocks() {
			doc, err := blocks.LoadDoc(tx, noteID)
			if err != nil {
				return err
			}
			if node := doc.FindTask(id); node != nil {
				applyFields(node)
				if err := blocks.PersistDoc(tx, noteID, doc); err != nil {
					return err
				}
			}
		} else if row.isV2() {
			doc, err := prosemirror.Parse(row.ContentJSON)
			if err != nil {
				return err
			}
			if node := doc.FindTask(id); node != nil {
				applyFields(node)
				if err := writeContentJSON(noteUpdates, doc); err != nil {
					return err
				}
			}
		} else if in.Text != nil || in.Checked != nil {
			noteUpdates["content"] = patchNoteContent(row.Content, id, in.Checked, in.Text)
		}

		if len(noteUpdates) == 0 {
			return nil
		}
		return tx.Table("notes").Where("id = ?", noteID).Updates(noteUpdates).Error
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

func patchNoteContent(content, todoID string, checked *bool, text *string) string {
	pattern := fmt.Sprintf(`<li[^>]*\sdata-id="%s"[^>]*>.*?</li>`, regexp.QuoteMeta(todoID))
	re := regexp.MustCompile(pattern)

	return re.ReplaceAllStringFunc(content, func(liBlock string) string {
		if checked != nil {
			checkedVal := "false"
			if *checked {
				checkedVal = "true"
			}
			liBlock = regexp.MustCompile(`data-checked="[^"]*"`).
				ReplaceAllString(liBlock, fmt.Sprintf(`data-checked="%s"`, checkedVal))

			inputNew := `<input type="checkbox">`
			if *checked {
				inputNew = `<input type="checkbox" checked="checked">`
			}
			liBlock = regexp.MustCompile(`<input type="checkbox"[^>]*>`).
				ReplaceAllString(liBlock, inputNew)
		}

		if text != nil {
			textRe := regexp.MustCompile(`(<div><p>)(.*?)(</p></div>)`)
			escaped := html.EscapeString(*text)
			liBlock = textRe.ReplaceAllStringFunc(liBlock, func(match string) string {
				subs := textRe.FindStringSubmatch(match)
				if len(subs) < 4 {
					return match
				}
				return subs[1] + escaped + subs[3]
			})
		}

		return liBlock
	})
}

func (s *Service) Remove(id string, userID uuid.UUID) error {
	t, err := s.FindOne(id, userID)
	if err != nil {
		return err
	}

	if t.NoteID == nil {
		res := s.db.Where("id = ? AND user_id = ?", id, userID).Delete(&Todo{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	}
	noteID := *t.NoteID

	return s.db.Transaction(func(tx *gorm.DB) error {
		row, err := loadNoteContent(tx, noteID)
		if err != nil {
			return err
		}

		noteUpdates := map[string]any{}
		removed := []string{id}
		if row.isBlocks() {
			doc, err := blocks.LoadDoc(tx, noteID)
			if err != nil {
				return err
			}
			if ids := doc.RemoveTask(id); len(ids) > 0 {
				removed = ids
				if err := blocks.PersistDoc(tx, noteID, doc); err != nil {
					return err
				}
			}
		} else if row.isV2() {
			doc, err := prosemirror.Parse(row.ContentJSON)
			if err != nil {
				return err
			}
			if ids := doc.RemoveTask(id); len(ids) > 0 {
				removed = ids
				if err := writeContentJSON(noteUpdates, doc); err != nil {
					return err
				}
			}
		}

		res := tx.Where("id IN ? AND note_id = ?", removed, noteID).Delete(&Todo{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}

		// note: <li> not found in content/preview is fine, skip writing it back
		noteUpdates["todo_total"] = gorm.Expr("(SELECT COUNT(*) FROM todos WHERE note_id = ?)", noteID)
		noteUpdates["todo_done"] = gorm.Expr("(SELECT COUNT(*) FROM todos WHERE note_id = ? AND checked = true)", noteID)
		// preview v2 sudah datar, jadi child punya <li> sendiri yang perlu dihapus satu per satu
		preview, previewChanged := row.Preview, false
		for _, rid := range removed {
			if next, ok := removeTodoFromContent(preview, rid); ok {
				preview, previewChanged = next, true
			}
		}
		if previewChanged {
			noteUpdates["preview"] = preview
		}
		if !row.isV2() {
			if content, ok := removeTodoFromContent(row.Content, id); ok {
				noteUpdates["content"] = content
			}
		}

		return tx.Table("notes").Where("id = ?", noteID).Updates(noteUpdates).Error
	})
}

// removeTodoFromContent strips the todo's <li>. bool = found.
func removeTodoFromContent(content, todoID string) (string, bool) {
	pattern := fmt.Sprintf(`<li[^>]*\sdata-id="%s"[^>]*>.*?</li>`, regexp.QuoteMeta(todoID))
	re := regexp.MustCompile(pattern)
	if !re.MatchString(content) {
		return content, false
	}
	return re.ReplaceAllString(content, ""), true
}

func (s *Service) FindGroupByCreatedAt(userID uuid.UUID, from, to time.Time, loc *time.Location) ([]DateGroup, error) {
	start := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc)
	end := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)

	var todos []Todo
	err := s.db.
		Joins("JOIN notes ON notes.id = todos.note_id").
		Where("notes.user_id = ? AND notes.archived = false", userID).
		Where("todos.created_at >= ? AND todos.created_at < ?", start, end).
		Order("todos.created_at ASC").
		Find(&todos).Error
	if err != nil {
		return nil, err
	}

	order := []string{}
	groups := map[string][]TodoResponse{}
	for _, t := range todos {
		key := t.CreatedAt.In(loc).Format("2006-01-02")
		if _, exists := groups[key]; !exists {
			order = append(order, key)
		}
		groups[key] = append(groups[key], ToResponse(t))
	}

	out := make([]DateGroup, len(order))
	for i, key := range order {
		out[i] = DateGroup{Date: key, Todos: groups[key]}
	}
	return out, nil
}

func (s *Service) FindGroupByDeadline(userID uuid.UUID) ([]DeadlineGroup, error) {
	var todos []Todo
	err := s.db.
		Joins("JOIN notes ON notes.id = todos.note_id").
		Where("notes.user_id = ? AND notes.archived = false", userID).
		Order("todos.deadline ASC NULLS LAST, todos.created_at ASC").
		Find(&todos).Error
	if err != nil {
		return nil, err
	}

	order := []string{}
	groups := map[string][]TodoResponse{}
	for _, t := range todos {
		key := "none"
		if t.Deadline != nil {
			key = t.Deadline.Format("2006-01-02")
		}
		if _, exists := groups[key]; !exists {
			order = append(order, key)
		}
		groups[key] = append(groups[key], ToResponse(t))
	}

	out := make([]DeadlineGroup, len(order))
	for i, key := range order {
		var dl *string
		if key != "none" {
			dl = &key
		}
		out[i] = DeadlineGroup{Deadline: dl, Todos: groups[key]}
	}
	return out, nil
}

func (s *Service) FindGroupByToday(userID uuid.UUID, date time.Time) (TodayGroups, error) {
	var todayTodos []Todo
	if err := s.db.
		Joins("JOIN notes ON notes.id = todos.note_id").
		Where("notes.user_id = ? AND notes.archived = false AND todos.checked = false AND todos.today = ?", userID, date).
		Order("todos.created_at ASC").
		Find(&todayTodos).Error; err != nil {
		return TodayGroups{}, err
	}

	var overdueTodos []Todo
	if err := s.db.
		Joins("JOIN notes ON notes.id = todos.note_id").
		Where("notes.user_id = ? AND notes.archived = false AND todos.checked = false AND todos.today IS NOT NULL AND todos.today < ?", userID, date).
		Order("todos.today ASC, todos.created_at ASC").
		Find(&overdueTodos).Error; err != nil {
		return TodayGroups{}, err
	}

	var completedTodos []Todo
	if err := s.db.
		Joins("JOIN notes ON notes.id = todos.note_id").
		Where("notes.user_id = ? AND notes.archived = false AND todos.checked = true AND todos.today IS NOT NULL AND todos.today <= ?", userID, date).
		Order("todos.today DESC, todos.created_at ASC").
		Find(&completedTodos).Error; err != nil {
		return TodayGroups{}, err
	}

	return TodayGroups{
		Today:     ToResponses(todayTodos),
		Overdue:   ToResponses(overdueTodos),
		Completed: ToResponses(completedTodos),
	}, nil
}

type noteContent struct {
	Content        string
	Preview        string
	ContentJSON    json.RawMessage
	ContentVersion int
}

func (n noteContent) isV2() bool {
	return n.ContentVersion == 2 && len(n.ContentJSON) > 0
}

func (n noteContent) isBlocks() bool {
	return n.ContentVersion >= 3
}

func loadNoteContent(tx *gorm.DB, noteID string) (noteContent, error) {
	var row noteContent
	err := tx.Table("notes").
		Select("content, preview, content_json, content_version").
		Where("id = ?", noteID).
		Scan(&row).Error
	return row, err
}

func writeContentJSON(updates map[string]any, doc *prosemirror.Node) error {
	raw, err := doc.Marshal()
	if err != nil {
		return err
	}
	updates["content_json"] = string(raw)
	return nil
}

// priority "none" di DB = "" di editor (lihat normalizePriority di FE)
func priorityAttr(p Priority) string {
	if p == PriorityNone {
		return ""
	}
	return string(p)
}

func nullableDate(s *string) any {
	if s == nil || *s == "" {
		return nil
	}
	return *s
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
