package templates

import (
	"time"

	"github.com/google/uuid"
)

type CreateTemplateInput struct {
	NoteID string `json:"noteId" binding:"required"`
	Name   string `json:"name"`
}

type UseTemplateInput struct {
	ID       string     `json:"id" binding:"required"`
	FolderID *uuid.UUID `json:"folderId"`
	ParentID *string    `json:"parentId"`
}

type TemplateResponse struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
}

func ToResponse(t Template) TemplateResponse {
	return TemplateResponse{ID: t.ID, Name: t.Name, CreatedAt: t.CreatedAt}
}
