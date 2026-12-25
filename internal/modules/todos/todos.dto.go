package todos

import (
	"time"

	"my-note-be/internal/utils"
)

type TodoInput struct {
	ID         string   `json:"id" binding:"required"`
	NoteID     string   `json:"noteId"`
	Text       string   `json:"text"`
	Checked    bool     `json:"checked"`
	Deadline   *string  `json:"deadline"`
	Today      *string  `json:"today"`
	Priority   Priority `json:"priority"`
	Tags       []string `json:"tags"`
	LastTodoID *string  `json:"lastTodoId"`
}

type TodoUpdateInput struct {
	Text     *string              `json:"text"`
	Checked  *bool                `json:"checked"`
	Deadline utils.OptionalString `json:"deadline"`
	Today    utils.OptionalString `json:"today"`
	Priority *Priority            `json:"priority"`
	Tags     *[]string            `json:"tags"`
}

type NoteRef struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Secret bool   `json:"secret"`
	Total  int    `json:"total"`
	Done   int    `json:"done"`
}

type TodoResponse struct {
	ID         string    `json:"id"`
	NoteID     *string   `json:"noteId"`
	ParentID   *string   `json:"parentId"`
	Position   int       `json:"position"`
	Text       string    `json:"text"`
	Checked    bool      `json:"checked"`
	Deadline   *string   `json:"deadline"`
	Today      *string   `json:"today"`
	Priority   Priority  `json:"priority"`
	Tags       []string  `json:"tags"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
	Note       *NoteRef  `json:"note,omitempty"`
	ChildCount int       `json:"childCount,omitempty"`
	ChildDone  int       `json:"childDone,omitempty"`
	GroupKey   string    `json:"groupKey,omitempty"`
	GroupTotal int       `json:"groupTotal,omitempty"`
}

type DateGroup struct {
	Date  string         `json:"date"`
	Todos []TodoResponse `json:"todos"`
}

type DeadlineGroup struct {
	Deadline *string        `json:"deadline"`
	Todos    []TodoResponse `json:"todos"`
}

type TodayGroups struct {
	Today     []TodoResponse `json:"today"`
	Overdue   []TodoResponse `json:"overdue"`
	Completed []TodoResponse `json:"completed"`
}
