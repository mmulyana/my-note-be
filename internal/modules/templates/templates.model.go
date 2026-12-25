package templates

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type Template struct {
	ID             uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	UserID         uuid.UUID       `gorm:"type:uuid;not null" json:"-"`
	Name           string          `gorm:"size:200;not null" json:"name"`
	Content        string          `gorm:"type:text;not null;default:''" json:"-"`
	ContentJSON    json.RawMessage `gorm:"column:content_json;type:jsonb" json:"-"`
	CoverStyle     string          `gorm:"column:cover_style;not null;default:'banner'" json:"-"`
	CoverPath      string          `gorm:"column:cover_path;not null;default:''" json:"-"`
	CoverThumbPath string          `gorm:"column:cover_thumb_path;not null;default:''" json:"-"`
	CoverPosition  int             `gorm:"column:cover_position;not null" json:"-"`
	Todos          json.RawMessage `gorm:"type:jsonb;not null;default:'[]'" json:"-"`
	Labels         json.RawMessage `gorm:"type:jsonb;not null;default:'[]'" json:"-"`
	Links          json.RawMessage `gorm:"type:jsonb;not null;default:'[]'" json:"-"`
	Attachments    json.RawMessage `gorm:"type:jsonb;not null;default:'[]'" json:"-"`
	CreatedAt      time.Time       `json:"createdAt"`
	UpdatedAt      time.Time       `json:"updatedAt"`
}
