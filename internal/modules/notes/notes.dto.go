package notes

import (
	"encoding/json"

	"my-note-be/internal/modules/blocks"

	"github.com/google/uuid"
)

type CreateNoteInput struct {
	ID             string          `json:"id" binding:"required"`
	Content        string          `json:"content"`
	ContentJSON    json.RawMessage `json:"contentJson"`
	TodoDiff       TodoDiff        `json:"todoDiff"`
	LinkDiff       LinkDiff        `json:"linkDiff"`
	AttachmentDiff AttachmentDiff  `json:"attachmentDiff"`
	Labels         []string        `json:"labels"`
	FolderID       *uuid.UUID      `json:"folderId"`
	ParentID       *string         `json:"parentId"`
}

type SaveNoteInput struct {
	Content        string          `json:"content"`
	ContentJSON    json.RawMessage `json:"contentJson"`
	BlockDiff      *blocks.Diff    `json:"blockDiff"`
	Preview        string          `json:"preview"`
	TodoDiff       TodoDiff        `json:"todoDiff"`
	LinkDiff       LinkDiff        `json:"linkDiff"`
	AttachmentDiff AttachmentDiff  `json:"attachmentDiff"`
	Labels         []string        `json:"labels"`
	FolderID       *uuid.UUID      `json:"folderId"`
	Pinned         *bool           `json:"pinned"`
	Archived       *bool           `json:"archived"`
	Secret         *bool           `json:"secret"`
	CoverStyle     *string         `json:"coverStyle"`
	Cover          json.RawMessage `json:"cover"`
}

type CountsResponse struct {
	Notes   int64            `json:"notes"`
	Todos   int64            `json:"todos"`
	Labels  int64            `json:"labels"`
	Archive int64            `json:"archive"`
	Folders map[string]int64 `gorm:"-" json:"folders"`
}

type TodoDiff struct {
	Added   []TodoInput  `json:"added"`
	Updated []TodoUpdate `json:"updated"`
	Removed []string     `json:"removed"`
}

type TodoInput struct {
	ID       string       `json:"id"`
	Checked  bool         `json:"checked"`
	Text     string       `json:"text"`
	Deadline *string      `json:"deadline"`
	Today    *string      `json:"today"`
	Priority TodoPriority `json:"priority"`
	Tags     []string     `json:"tags"`
}

type TodoUpdate struct {
	ID     string                     `json:"id"`
	Fields map[string]json.RawMessage `json:"fields"`
}

// LinkDiff: kontraknya sama kayak TodoDiff — id dipegang client, yang dikirim cuma yang berubah
type LinkDiff struct {
	Added   []LinkInput  `json:"added"`
	Updated []LinkUpdate `json:"updated"`
	Removed []string     `json:"removed"`
}

type LinkInput struct {
	ID          string `json:"id"`
	URL         string `json:"url"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Image       string `json:"image"`
	Favicon     string `json:"favicon"`
	SiteName    string `json:"siteName"`
}

type LinkUpdate struct {
	ID     string                     `json:"id"`
	Fields map[string]json.RawMessage `json:"fields"`
}

type AttachmentDiff struct {
	Added   []AttachmentInput `json:"added"`
	Removed []string          `json:"removed"`
}

type AttachmentInput struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	ThumbPath string `json:"thumbPath"`
	Mime      string `json:"mime"`
	Size      int64  `json:"size"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}

// MoveNoteInput: the notes that sit directly above (PrevID) and below (NextID) the dropped note; at least one is required
type MoveNoteInput struct {
	PrevID *string `json:"prevId"`
	NextID *string `json:"nextId"`
}

type ParentNoteInput struct {
	ParentID *string `json:"parentId"`
}

type FlagsNoteInput struct {
	Pinned     *bool           `json:"pinned"`
	Archived   *bool           `json:"archived"`
	Secret     *bool           `json:"secret"`
	CoverStyle *string         `json:"coverStyle"`
	Cover      json.RawMessage `json:"cover"`
}

// CoverInput dikirim di field cover: tidak ada = tidak berubah, null = hapus cover, objek = ganti
type CoverInput struct {
	Path      string `json:"path"`
	ThumbPath string `json:"thumbPath"`
	Position  int    `json:"position"`
}

type SetFolderInput struct {
	IDs      []string   `json:"ids" binding:"required,min=1"`
	FolderID *uuid.UUID `json:"folderId"`
}
