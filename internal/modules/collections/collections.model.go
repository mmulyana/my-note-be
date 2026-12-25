package collections

import (
	"time"

	"github.com/google/uuid"
)

const (
	ItemTypeImage = "image"
	ItemTypeLink  = "link"
)

type Collection struct {
	ID        uuid.UUID `gorm:"type:uuid;default:gen_random_uuid()" json:"id"`
	UserID    uuid.UUID `gorm:"type:uuid;not null;index" json:"-"`
	Name      string    `gorm:"size:120;not null" json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type Item struct {
	ID           uuid.UUID  `gorm:"type:uuid;default:gen_random_uuid()" json:"id"`
	UserID       uuid.UUID  `gorm:"type:uuid;not null;index" json:"-"`
	CollectionID *uuid.UUID `gorm:"type:uuid" json:"collectionId"`
	Type         string     `gorm:"size:16;not null" json:"type"`
	URL          string     `gorm:"column:url;not null;default:''" json:"url"`
	Title        string     `gorm:"not null;default:''" json:"title"`
	Description  string     `gorm:"not null;default:''" json:"description"`
	Image        string     `gorm:"not null;default:''" json:"image"`
	Favicon      string     `gorm:"not null;default:''" json:"favicon"`
	SiteName     string     `gorm:"not null;default:''" json:"siteName"`
	Path         string     `gorm:"not null;default:''" json:"path"`
	ThumbPath    string     `gorm:"not null;default:''" json:"thumbPath"`
	Mime         string     `gorm:"not null;default:''" json:"mime"`
	Size         int64      `gorm:"not null;default:0" json:"size"`
	Width        int        `gorm:"not null;default:0" json:"width"`
	Height       int        `gorm:"not null;default:0" json:"height"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

func (Item) TableName() string { return "collection_items" }
