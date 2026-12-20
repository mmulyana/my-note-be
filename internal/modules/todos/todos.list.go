package todos

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	StatusOverdue = "overdue"
	StatusOpen    = "open"
	StatusDone    = "done"

	SortPriority = "priority"
	SortOverdue  = "overdue"
	SortUpdated  = "updated"
)

const priorityRank = `(CASE todos.priority WHEN 'high' THEN 3 WHEN 'medium' THEN 2 WHEN 'low' THEN 1 ELSE 0 END)`

// contentOrder mengikuti urutan todo di dalam note: v2+ memakai position, note HTML lama memakai letak data-id di konten
const contentOrder = `CASE WHEN notes.content_version >= 2 THEN todos.position
	ELSE NULLIF(strpos(notes.content, 'data-id="' || todos.id || '"'), 0) END ASC NULLS LAST`

type ListFilter struct {
	ParentID       *string
	LabelID        *uuid.UUID
	FolderIDs      []uuid.UUID
	NoFolder       bool
	Priorities     []Priority
	Status         string
	ExcludeOverdue bool
	Sort           string
	Desc           bool
	Today          time.Time
}

type listRow struct {
	Todo
	NoteTitle  string
	NoteSecret bool
	ChildCount int
	ChildDone  int
}

func parseListFilter(c *gin.Context) (ListFilter, error) {
	f := ListFilter{Desc: true}

	for _, raw := range splitCSV(c.Query("folderIds")) {
		id, err := uuid.Parse(raw)
		if err != nil {
			return f, errors.New("invalid folderIds")
		}
		f.FolderIDs = append(f.FolderIDs, id)
	}
	if v, err := strconv.ParseBool(c.Query("noFolder")); err == nil {
		f.NoFolder = v
	}

	for _, raw := range splitCSV(c.Query("todoPriority")) {
		switch p := Priority(raw); p {
		case PriorityNone, PriorityLow, PriorityMedium, PriorityHigh:
			f.Priorities = append(f.Priorities, p)
		default:
			return f, errors.New("invalid todoPriority")
		}
	}

	switch s := c.Query("todoStatus"); s {
	case "", StatusOverdue, StatusOpen, StatusDone:
		f.Status = s
	default:
		return f, errors.New("invalid todoStatus")
	}

	switch s := c.Query("sort"); s {
	case "", SortPriority, SortOverdue, SortUpdated:
		f.Sort = s
	default:
		return f, errors.New("invalid sort")
	}

	switch c.Query("order") {
	case "", "desc":
	case "asc":
		f.Desc = false
	default:
		return f, errors.New("invalid order")
	}

	if raw := c.Query("parentId"); raw != "" {
		f.ParentID = &raw
	}

	if v, err := strconv.ParseBool(c.Query("excludeOverdue")); err == nil {
		f.ExcludeOverdue = v
	}

	f.Today = time.Now().UTC()
	if raw := c.Query("date"); raw != "" {
		d, err := time.Parse("2006-01-02", raw)
		if err != nil {
			return f, errors.New("invalid date")
		}
		f.Today = d
	}
	return f, nil
}

func splitCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (f ListFilter) scope(db *gorm.DB) *gorm.DB {
	if f.ParentID != nil {
		return db.Where("todos.parent_id = ?", *f.ParentID)
	}
	db = db.Where("todos.parent_id IS NULL")
	if f.LabelID != nil {
		db = db.Joins("JOIN note_labels nl ON nl.note_id = todos.note_id").Where("nl.label_id = ?", *f.LabelID)
	}
	switch {
	case len(f.FolderIDs) > 0 && f.NoFolder:
		db = db.Where("(notes.folder_id IN ? OR notes.folder_id IS NULL)", f.FolderIDs)
	case len(f.FolderIDs) > 0:
		db = db.Where("notes.folder_id IN ?", f.FolderIDs)
	case f.NoFolder:
		db = db.Where("notes.folder_id IS NULL")
	}
	if len(f.Priorities) > 0 {
		db = db.Where("todos.priority IN ?", f.Priorities)
	}
	switch f.Status {
	case StatusOverdue:
		db = db.Where("todos.checked = false AND todos.deadline < ?::date", f.Today.Format("2006-01-02"))
	case StatusOpen:
		db = db.Where("todos.checked = false")
	case StatusDone:
		db = db.Where("todos.checked = true")
	}
	if f.ExcludeOverdue {
		db = db.Where("(todos.checked = true OR todos.deadline IS NULL OR todos.deadline >= ?::date)", f.Today.Format("2006-01-02"))
	}
	return db
}

func (f ListFilter) dir() string {
	if f.Desc {
		return "DESC"
	}
	return "ASC"
}

func (f ListFilter) order(db *gorm.DB) *gorm.DB {
	if f.ParentID != nil {
		return db.Order(contentOrder).Order("todos.id")
	}
	switch f.Sort {
	case SortPriority:
		db = db.Order(priorityRank + " " + f.dir())
	case SortOverdue:
		db = db.Order(gorm.Expr("(CASE WHEN todos.checked = false AND todos.deadline < ?::date THEN 1 ELSE 0 END) "+f.dir(), f.Today.Format("2006-01-02"))).
			Order("todos.deadline ASC NULLS LAST")
	case SortUpdated:
		db = db.Order("todos.updated_at " + f.dir())
	}
	return db.Order("COALESCE(notes.updated_at, todos.created_at) DESC").Order("notes.id").Order(contentOrder).Order("todos.id")
}

func (s *Service) FindAll(userID uuid.UUID, f ListFilter, page, limit int) ([]listRow, int64, error) {
	base := func() *gorm.DB {
		return f.scope(s.db.Table("todos").
			Joins("LEFT JOIN notes ON notes.id = todos.note_id").
			Joins("LEFT JOIN folders ON folders.id = notes.folder_id AND folders.deleted_at IS NULL").
			Where("(notes.user_id = ? AND notes.archived = false) OR todos.user_id = ?", userID, userID))
	}

	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var rows []listRow
	err := f.order(base()).
		Select(`todos.*, COALESCE(notes.title, '') AS note_title, COALESCE(notes.secret, false) OR COALESCE(folders.secret, false) AS note_secret,
			(SELECT COUNT(*) FROM todos c WHERE c.parent_id = todos.id) AS child_count,
			(SELECT COUNT(*) FROM todos c WHERE c.parent_id = todos.id AND c.checked) AS child_done`).
		Offset((page - 1) * limit).
		Limit(limit).
		Scan(&rows).Error
	return rows, total, err
}

func ToListResponses(rows []listRow) []TodoResponse {
	out := make([]TodoResponse, len(rows))
	for i, r := range rows {
		res := ToResponse(r.Todo)
		if r.NoteID != nil {
			res.Note = &NoteRef{ID: *r.NoteID, Title: r.NoteTitle, Secret: r.NoteSecret}
		}
		res.ChildCount = r.ChildCount
		res.ChildDone = r.ChildDone
		out[i] = res
	}
	return out
}
