package templates

import (
	"errors"
	"net/http"

	"my-note-be/internal/helpers"
	"my-note-be/internal/modules/notes"
	"my-note-be/internal/response"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Handler struct {
	service *Service
}

func NewHandler(db *gorm.DB) *Handler {
	return &Handler{service: NewService(db)}
}

func (h *Handler) FindAll(c *gin.Context) {
	uid, ok := helpers.ParseUserID(c)
	if !ok {
		return
	}
	rows, err := h.service.FindAll(uid)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]TemplateResponse, 0, len(rows))
	for _, t := range rows {
		out = append(out, ToResponse(t))
	}
	response.OK(c, "success", out)
}

func (h *Handler) Create(c *gin.Context) {
	var in CreateTemplateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	uid, ok := helpers.ParseUserID(c)
	if !ok {
		return
	}
	t, err := h.service.Create(uid, in)
	if err != nil {
		respondLookupError(c, err, "note not found")
		return
	}
	response.Created(c, "created", ToResponse(*t))
}

func (h *Handler) Use(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var in UseTemplateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	uid, ok := helpers.ParseUserID(c)
	if !ok {
		return
	}
	note, err := h.service.Use(uid, id, in)
	if err != nil {
		if errors.Is(err, notes.ErrInvalidParent) {
			response.Error(c, http.StatusBadRequest, err.Error())
			return
		}
		respondLookupError(c, err, "template not found")
		return
	}
	response.Created(c, "created", notes.ToDetailResponse(*note))
}

func (h *Handler) Remove(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	uid, ok := helpers.ParseUserID(c)
	if !ok {
		return
	}
	if err := h.service.Remove(id, uid); err != nil {
		respondLookupError(c, err, "template not found")
		return
	}
	response.OK(c, "deleted", nil)
}

func parseID(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "invalid id")
		return uuid.Nil, false
	}
	return id, true
}

func respondLookupError(c *gin.Context, err error, notFound string) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		response.Error(c, http.StatusNotFound, notFound)
		return
	}
	response.Error(c, http.StatusInternalServerError, err.Error())
}
