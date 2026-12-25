package notes

import (
	"encoding/json"
	"time"

	"my-note-be/internal/modules/folders"
	"my-note-be/internal/modules/labels"

	"github.com/google/uuid"
)

type TodoPriority string

const (
	PriorityNone   TodoPriority = "none"
	PriorityLow    TodoPriority = "low"
	PriorityMedium TodoPriority = "medium"
	PriorityHigh   TodoPriority = "high"
)

type Note struct {
	ID             string          `gorm:"type:text;primaryKey" json:"id"`
	UserID         uuid.UUID       `gorm:"type:uuid;not null" json:"userId"`
	FolderID       *uuid.UUID      `gorm:"type:uuid;null" json:"folderId"`
	ParentID       *string         `gorm:"type:text;null;index" json:"parentId"`
	Title          string          `gorm:"size:200;not null;default:''" json:"title"`
	Preview        string          `gorm:"type:text;not null;default:''" json:"preview"`
	Text           string          `gorm:"type:text;not null;default:''" json:"-"`
	Content        string          `gorm:"type:text;not null;default:''" json:"content"`
	ContentJSON    json.RawMessage `gorm:"column:content_json;type:jsonb" json:"-"`
	ContentVersion int             `gorm:"column:content_version;not null;default:1" json:"-"`
	TodoTotal      int             `gorm:"column:todo_total;not null;default:0" json:"todoTotal"`
	TodoDone       int             `gorm:"column:todo_done;not null;default:0" json:"todoDone"`
	Archived       bool            `gorm:"not null;default:false" json:"archived"`
	Pinned         bool            `gorm:"not null;default:false" json:"pinned"`
	Secret         bool            `gorm:"not null;default:false" json:"secret"`
	Position       float64         `gorm:"not null;default:0" json:"-"`
	CoverPath      string          `gorm:"column:cover_path;not null;default:''" json:"-"`
	CoverThumbPath string          `gorm:"column:cover_thumb_path;not null;default:''" json:"-"`
	CoverPosition  int             `gorm:"column:cover_position;not null;default:50" json:"-"`
	CoverStyle     string          `gorm:"column:cover_style;not null;default:'banner'" json:"-"`
	ChildCount     int             `gorm:"->;-:migration" json:"-"`
	CreatedAt      time.Time       `json:"createdAt"`
	UpdatedAt      time.Time       `json:"updatedAt"`

	Todos       []Todo          `gorm:"foreignKey:NoteID;constraint:OnDelete:CASCADE" json:"-"`
	Links       []Link          `gorm:"foreignKey:NoteID;constraint:OnDelete:CASCADE" json:"-"`
	Attachments []Attachment    `gorm:"foreignKey:NoteID;constraint:OnDelete:CASCADE" json:"-"`
	Labels      []labels.Label  `gorm:"many2many:note_labels;" json:"-"`
	Folder      *folders.Folder `gorm:"foreignKey:FolderID;references:ID" json:"-"`
	Parent      *Note           `gorm:"foreignKey:ParentID;references:ID" json:"-"`
	Children    []Note          `gorm:"foreignKey:ParentID;references:ID" json:"-"`
}

type Todo struct {
	ID        string          `gorm:"type:text;primaryKey" json:"id"`
	NoteID    string          `gorm:"type:text;not null;index" json:"noteId"`
	ParentID  *string         `gorm:"type:text" json:"parentId"`
	Position  int             `gorm:"not null;default:0" json:"position"`
	Text      string          `gorm:"type:text;not null;default:''" json:"text"`
	Checked   bool            `gorm:"not null;default:false" json:"checked"`
	Deadline  *time.Time      `gorm:"type:date" json:"-"`
	Today     *time.Time      `gorm:"type:date" json:"-"`
	Priority  TodoPriority    `gorm:"type:text;not null;default:'none'" json:"priority"`
	Tags      json.RawMessage `gorm:"type:jsonb;not null;default:'[]'" json:"-"`
	CreatedAt time.Time       `json:"createdAt"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

// Link nyalin links.Link. Ditaruh di sini biar note save nulis row-nya dalam transaksi yang sama, kayak Todo.
type Link struct {
	ID          string    `gorm:"type:text;primaryKey" json:"id"`
	NoteID      string    `gorm:"type:text;not null;index" json:"noteId"`
	URL         string    `gorm:"column:url;type:text;not null;default:''" json:"url"`
	Title       string    `gorm:"type:text;not null;default:''" json:"title"`
	Description string    `gorm:"type:text;not null;default:''" json:"description"`
	Image       string    `gorm:"type:text;not null;default:''" json:"image"`
	Favicon     string    `gorm:"type:text;not null;default:''" json:"favicon"`
	SiteName    string    `gorm:"column:site_name;type:text;not null;default:''" json:"siteName"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// note: Attachment cuma buat gambar yang diupload, gambar URL eksternal nggak masuk sini
type Attachment struct {
	ID        string    `gorm:"type:text;primaryKey" json:"id"`
	NoteID    string    `gorm:"type:text;not null;index" json:"noteId"`
	Path      string    `gorm:"type:text;not null" json:"path"`
	ThumbPath string    `gorm:"column:thumb_path;type:text;not null;default:''" json:"thumbPath"`
	Mime      string    `gorm:"type:text;not null;default:''" json:"mime"`
	Size      int64     `gorm:"not null;default:0" json:"size"`
	Width     int       `gorm:"not null;default:0" json:"width"`
	Height    int       `gorm:"not null;default:0" json:"height"`
	CreatedAt time.Time `json:"createdAt"`
}
