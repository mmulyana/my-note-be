package collections

import (
	"my-note-be/internal/utils"

	"github.com/google/uuid"
)

type CollectionInput struct {
	Name string `json:"name"`
}

type CreateItemInput struct {
	CollectionID *uuid.UUID `json:"collectionId"`
	Type         string     `json:"type"`
	URL          string     `json:"url"`
	Path         string     `json:"path"`
	ThumbPath    string     `json:"thumbPath"`
	Mime         string     `json:"mime"`
	Size         int64      `json:"size"`
	Width        int        `json:"width"`
	Height       int        `json:"height"`
}

type MoveItemInput struct {
	CollectionID utils.OptionalString `json:"collectionId"`
}

type ItemFilter struct {
	CollectionID *uuid.UUID
	Unsorted     bool
	Type         string
}

type CollectionResponse struct {
	Collection
	Count    int64  `json:"count"`
	Previews []Item `json:"previews"`
}

type UnsortedResponse struct {
	Count    int64  `json:"count"`
	Previews []Item `json:"previews"`
}

type ListResponse struct {
	Collections []CollectionResponse `json:"collections"`
	Unsorted    UnsortedResponse     `json:"unsorted"`
	Notes       []NoteCollection     `json:"notes"`
}
