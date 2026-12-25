package todos

import (
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"my-note-be/internal/modules/labels"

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

	GroupNote     = "note"
	GroupDate     = "date"
	GroupPriority = "priority"
	GroupTag      = "tag"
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
	GroupBy        string
	Tags           []string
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
	NoteTotal  int
	NoteDone   int
	GroupKey   string
	GroupTotal int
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

	f.Tags = labels.NormalizeTags(splitCSV(c.Query("tags")))

	switch g := c.Query("groupBy"); g {
	case "", GroupNote, GroupDate, GroupPriority, GroupTag:
		f.GroupBy = g
	default:
		return f, errors.New("invalid groupBy")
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
	if len(f.Tags) > 0 {
		db = db.Where("EXISTS (SELECT 1 FROM jsonb_array_elements_text(todos.tags) AS tag WHERE tag IN ?)", f.Tags)
	}
	if f.ExcludeOverdue {
		db = db.Where("(todos.checked = true OR todos.deadline IS NULL OR todos.deadline >= ?::date)", f.Today.Format("2006-01-02"))
	}
	return db
}

// joinTags menggandakan baris per tag, jadi todo dengan beberapa tag muncul di setiap grupnya.
// Tag todo rahasia tidak ikut karena judul grup akan membocorkannya.
func (f ListFilter) joinTags(db *gorm.DB) *gorm.DB {
	if f.GroupBy != GroupTag {
		return db
	}
	const lateral = "LEFT JOIN LATERAL (SELECT DISTINCT value AS tag FROM jsonb_array_elements_text(todos.tags)) group_tag ON NOT (COALESCE(notes.secret, false) OR COALESCE(folders.secret, false))"
	if len(f.Tags) > 0 {
		return db.Joins(lateral+" AND group_tag.tag IN ?", f.Tags)
	}
	return db.Joins(lateral)
}

func (f ListFilter) dir() string {
	if f.Desc {
		return "DESC"
	}
	return "ASC"
}

// groupKey: todo selesai yang deadline-nya lewat masuk 'earlier', biar 'overdue' cuma berisi yang masih harus dikejar.
// Minggu berakhir hari Minggu.
func (f ListFilter) groupKey() string {
	switch f.GroupBy {
	case GroupPriority:
		return "todos.priority::text"
	case GroupTag:
		return "COALESCE('#' || group_tag.tag, 'none')"
	case GroupDate:
		day := func(offset int) string {
			return "'" + f.Today.AddDate(0, 0, offset).Format("2006-01-02") + "'::date"
		}
		untilSunday := (7 - int(f.Today.Weekday())) % 7
		return `(CASE
			WHEN todos.deadline IS NULL THEN 'none'
			WHEN todos.deadline < ` + day(0) + ` THEN (CASE WHEN todos.checked THEN 'earlier' ELSE 'overdue' END)
			WHEN todos.deadline = ` + day(0) + ` THEN 'today'
			WHEN todos.deadline = ` + day(1) + ` THEN 'tomorrow'
			WHEN todos.deadline <= ` + day(untilSunday) + ` THEN 'week'
			ELSE 'later' END)`
	default:
		return ""
	}
}

func (f ListFilter) order(db *gorm.DB) *gorm.DB {
	if f.ParentID != nil {
		return db.Order(contentOrder).Order("todos.id")
	}
	switch f.GroupBy {
	case GroupNote:
		db = db.Order("(todos.note_id IS NULL)").Order("notes.updated_at DESC NULLS LAST").Order("notes.id")
	case GroupDate:
		db = db.Order("array_position(ARRAY['overdue','today','tomorrow','week','later','none','earlier'], " + f.groupKey() + ")")
	case GroupPriority:
		db = db.Order(priorityRank + " DESC")
	case GroupTag:
		db = db.Order("group_tag.tag ASC NULLS LAST")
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
	if f.GroupBy == GroupDate {
		db = db.Order("todos.deadline ASC NULLS LAST")
	}
	return db.Order("COALESCE(notes.updated_at, todos.created_at) DESC").Order("notes.id").Order(contentOrder).Order("todos.id")
}

func (s *Service) FindAll(userID uuid.UUID, f ListFilter, page, limit int) ([]listRow, int64, error) {
	base := func() *gorm.DB {
		return f.scope(f.joinTags(s.db.Table("todos").
			Joins("LEFT JOIN notes ON notes.id = todos.note_id").
			Joins("LEFT JOIN folders ON folders.id = notes.folder_id AND folders.deleted_at IS NULL")).
			Where("(notes.user_id = ? AND notes.archived = false) OR todos.user_id = ?", userID, userID))
	}

	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}

	groupColumns := ""
	if key := f.groupKey(); key != "" {
		groupColumns = ", " + key + " AS group_key, COUNT(*) OVER (PARTITION BY " + key + ") AS group_total"
	}

	var rows []listRow
	err := f.order(base()).
		Select(`todos.*, COALESCE(notes.title, '') AS note_title, COALESCE(notes.secret, false) OR COALESCE(folders.secret, false) AS note_secret,
			(SELECT COUNT(*) FROM todos c WHERE c.parent_id = todos.id) AS child_count,
			(SELECT COUNT(*) FROM todos c WHERE c.parent_id = todos.id AND c.checked) AS child_done,
			(SELECT COUNT(*) FROM todos n WHERE n.note_id = todos.note_id) AS note_total,
			(SELECT COUNT(*) FROM todos n WHERE n.note_id = todos.note_id AND n.checked) AS note_done` + groupColumns).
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
			res.Note = &NoteRef{ID: *r.NoteID, Title: r.NoteTitle, Secret: r.NoteSecret, Total: r.NoteTotal, Done: r.NoteDone}
		}
		res.ChildCount = r.ChildCount
		res.ChildDone = r.ChildDone
		res.GroupKey = r.GroupKey
		res.GroupTotal = r.GroupTotal
		out[i] = res
	}
	return out
}

type TagCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func (s *Service) Tags(userID uuid.UUID) ([]TagCount, error) {
	var used []TagCount
	err := s.db.Raw(`
		SELECT tag AS name, COUNT(*) AS count
		FROM todos
		LEFT JOIN notes ON notes.id = todos.note_id
		CROSS JOIN LATERAL jsonb_array_elements_text(todos.tags) AS tag
		WHERE (notes.user_id = ? AND notes.archived = false) OR todos.user_id = ?
		GROUP BY tag`, userID, userID).Scan(&used).Error
	if err != nil {
		return nil, err
	}

	var names []string
	if err := s.db.Table("labels").Where("user_id = ?", userID).Pluck("name", &names).Error; err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, u := range used {
		seen[u.Name] = true
	}
	for _, n := range names {
		n = strings.ToLower(n)
		if !seen[n] {
			seen[n] = true
			used = append(used, TagCount{Name: n})
		}
	}
	sort.Slice(used, func(i, j int) bool {
		if used[i].Count != used[j].Count {
			return used[i].Count > used[j].Count
		}
		return used[i].Name < used[j].Name
	})
	return used, nil
}
