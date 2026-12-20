package blocks

import (
	"encoding/json"
	"time"
)

type Block struct {
	ID         string          `gorm:"type:text;primaryKey" json:"id"`
	NoteID     string          `gorm:"type:text;not null;index:blocks_note_position_idx,priority:1" json:"noteId"`
	Type       string          `gorm:"type:text;not null" json:"type"`
	Attributes json.RawMessage `gorm:"type:jsonb;not null;default:'{}'" json:"attributes"`
	Content    json.RawMessage `gorm:"type:jsonb;not null;default:'[]'" json:"content"`
	Text       string          `gorm:"type:text;not null;default:''" json:"-"`
	Position   float64         `gorm:"not null;index:blocks_note_position_idx,priority:2" json:"position"`
	CreatedAt  time.Time       `json:"createdAt"`
	UpdatedAt  time.Time       `json:"updatedAt"`
}
