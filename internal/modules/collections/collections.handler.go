package collections

import (
	"errors"
	"net/http"
	"strconv"

	"my-note-be/internal/helpers"
	"my-note-be/internal/response"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	defaultLimit = 40
	maxLimit     = 100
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
	list, err := h.service.FindAll(uid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, "ok", list)
}

func (h *Handler) Create(c *gin.Context) {
	uid, ok := helpers.ParseUserID(c)
	if !ok {
		return
	}
	var in CollectionInput
	if !bind(c, &in) {
		return
	}
	col, err := h.service.Create(uid, in)
	if err != nil {
		respondError(c, err)
		return
	}
	response.Created(c, "created", col)
}

func (h *Handler) Rename(c *gin.Context) {
	id, uid, ok := parseIDs(c)
	if !ok {
		return
	}
	var in CollectionInput
	if !bind(c, &in) {
		return
	}
	col, err := h.service.Rename(id, uid, in)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, "updated", col)
}

func (h *Handler) Remove(c *gin.Context) {
	id, uid, ok := parseIDs(c)
	if !ok {
		return
	}
	if err := h.service.Remove(id, uid); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, "deleted", nil)
}

func (h *Handler) FindItems(c *gin.Context) {
	uid, ok := helpers.ParseUserID(c)
	if !ok {
		return
	}

	var f ItemFilter
	switch raw := c.Query("collectionId"); raw {
	case "":
	case "none":
		f.Unsorted = true
	default:
		id, err := uuid.Parse(raw)
		if err != nil {
			response.Error(c, http.StatusBadRequest, "invalid collectionId")
			return
		}
		f.CollectionID = &id
	}
	f.Type = c.Query("type")
	if f.Type != "" && f.Type != ItemTypeImage && f.Type != ItemTypeLink {
		respondError(c, ErrInvalidType)
		return
	}

	page := positiveQuery(c, "page", 1)
	limit := min(positiveQuery(c, "limit", defaultLimit), maxLimit)

	if noteID := c.Query("noteId"); noteID != "" {
		items, total, err := h.service.FindNoteItems(uid, noteID, f.Type, page, limit)
		if err != nil {
			respondError(c, err)
			return
		}
		response.OKPaginated(c, "ok", items, page, limit, total)
		return
	}

	items, total, err := h.service.FindItems(uid, f, page, limit)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OKPaginated(c, "ok", items, page, limit, total)
}

func (h *Handler) CreateItem(c *gin.Context) {
	uid, ok := helpers.ParseUserID(c)
	if !ok {
		return
	}
	var in CreateItemInput
	if !bind(c, &in) {
		return
	}
	item, err := h.service.CreateItem(uid, in)
	if err != nil {
		respondError(c, err)
		return
	}
	response.Created(c, "created", item)
}

func (h *Handler) MoveItem(c *gin.Context) {
	id, uid, ok := parseIDs(c)
	if !ok {
		return
	}
	var in MoveItemInput
	if !bind(c, &in) {
		return
	}
	if !in.CollectionID.Present {
		response.Error(c, http.StatusBadRequest, "collectionId is required")
		return
	}
	var target *uuid.UUID
	if in.CollectionID.Value != nil {
		parsed, err := uuid.Parse(*in.CollectionID.Value)
		if err != nil {
			response.Error(c, http.StatusBadRequest, "invalid collectionId")
			return
		}
		target = &parsed
	}
	item, err := h.service.MoveItem(id, uid, target)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, "updated", item)
}

func (h *Handler) RemoveItem(c *gin.Context) {
	id, uid, ok := parseIDs(c)
	if !ok {
		return
	}
	if err := h.service.RemoveItem(id, uid); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, "deleted", nil)
}

func parseIDs(c *gin.Context) (id, uid uuid.UUID, ok bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "invalid id")
		return uuid.Nil, uuid.Nil, false
	}
	uid, ok = helpers.ParseUserID(c)
	return id, uid, ok
}

func bind(c *gin.Context, in any) bool {
	if err := c.ShouldBindJSON(in); err != nil {
		response.Error(c, http.StatusBadRequest, err.Error())
		return false
	}
	return true
}

func positiveQuery(c *gin.Context, key string, fallback int) int {
	if v, err := strconv.Atoi(c.Query(key)); err == nil && v > 0 {
		return v
	}
	return fallback
}

func respondError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		response.Error(c, http.StatusNotFound, "not found")
	case errors.Is(err, ErrInvalidName), errors.Is(err, ErrInvalidType),
		errors.Is(err, ErrInvalidURL), errors.Is(err, ErrInvalidImage):
		response.Error(c, http.StatusBadRequest, err.Error())
	default:
		response.Error(c, http.StatusInternalServerError, err.Error())
	}
}
