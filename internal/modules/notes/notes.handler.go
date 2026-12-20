package notes

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"my-note-be/internal/helpers"
	"my-note-be/internal/modules/blocks"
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

	var labelID *uuid.UUID
	if raw := c.Query("labelId"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			response.Error(c, http.StatusBadRequest, "invalid labelId")
			return
		}
		labelID = &id
	}

	var folderID *uuid.UUID
	if raw := c.Query("folderId"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			response.Error(c, http.StatusBadRequest, "invalid folderId")
			return
		}
		folderID = &id
	}

	// note: hasFolder=true => only notes inside a folder, false => only loose notes
	var hasFolder *bool
	if raw := c.Query("hasFolder"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			response.Error(c, http.StatusBadRequest, "invalid hasFolder")
			return
		}
		hasFolder = &v
	}

	var archived *bool
	if raw := c.Query("archived"); raw != "" {
		if v, err := strconv.ParseBool(raw); err == nil {
			archived = &v
		}
	}

	var pinned *bool
	if raw := c.Query("pinned"); raw != "" {
		if v, err := strconv.ParseBool(raw); err == nil {
			pinned = &v
		}
	}

	var hasTodo *bool
	if raw := c.Query("hasTodo"); raw != "" {
		if v, err := strconv.ParseBool(raw); err == nil {
			hasTodo = &v
		}
	}

	includeChildren := false
	if raw := c.Query("includeChildren"); raw != "" {
		if v, err := strconv.ParseBool(raw); err == nil {
			includeChildren = v
		}
	}

	limit := 50
	if raw := c.Query("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
			if limit > 100 {
				limit = 100
			}
		}
	}

	search := c.Query("q")

	tf, err := parseTodoFilter(c)
	if err != nil {
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}

	// note: cursor = id of the last note the client already has; client stops when a page returns < limit
	notes, err := h.service.FindAll(uid, labelID, folderID, hasFolder, archived, pinned, hasTodo, includeChildren, tf, search, c.Query("lastId"), limit)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	response.OK(c, "ok", ToListItemResponses(notes))
}

func parseTodoFilter(c *gin.Context) (TodoFilter, error) {
	tf := TodoFilter{Desc: true}

	for _, raw := range splitCSV(c.Query("folderIds")) {
		id, err := uuid.Parse(raw)
		if err != nil {
			return tf, errors.New("invalid folderIds")
		}
		tf.FolderIDs = append(tf.FolderIDs, id)
	}

	if v, err := strconv.ParseBool(c.Query("noFolder")); err == nil {
		tf.NoFolder = v
	}

	for _, raw := range splitCSV(c.Query("todoPriority")) {
		switch p := TodoPriority(raw); p {
		case PriorityNone, PriorityLow, PriorityMedium, PriorityHigh:
			tf.Priorities = append(tf.Priorities, p)
		default:
			return tf, errors.New("invalid todoPriority")
		}
	}

	switch s := c.Query("todoStatus"); s {
	case "", TodoStatusOverdue, TodoStatusOpen, TodoStatusDone:
		tf.Status = s
	default:
		return tf, errors.New("invalid todoStatus")
	}

	switch s := c.Query("sort"); s {
	case "", TodoSortPriority, TodoSortOverdue, TodoSortUpdated:
		tf.Sort = s
	default:
		return tf, errors.New("invalid sort")
	}

	switch c.Query("order") {
	case "", "desc":
	case "asc":
		tf.Desc = false
	default:
		return tf, errors.New("invalid order")
	}

	tf.Today = time.Now().UTC()
	if raw := c.Query("date"); raw != "" {
		d, err := time.Parse("2006-01-02", raw)
		if err != nil {
			return tf, errors.New("invalid date")
		}
		tf.Today = d
	}

	return tf, nil
}

func splitCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (h *Handler) Counts(c *gin.Context) {
	uid, ok := helpers.ParseUserID(c)
	if !ok {
		return
	}

	counts, err := h.service.Counts(uid)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	response.OK(c, "ok", counts)
}

func (h *Handler) FindOne(c *gin.Context) {
	id := c.Param("id")
	uid, ok := helpers.ParseUserID(c)
	if !ok {
		return
	}

	// note: opt-in supaya FE lama yang belum paham block tetap menerima content/contentJson
	if c.Query("blocks") == "1" {
		note, rows, more, err := h.service.FindOneWithBlocks(id, uid)
		if err != nil {
			respondLookupError(c, err)
			return
		}
		response.OK(c, "ok", ToDetailResponseWithBlocks(*note, rows, more))
		return
	}

	note, err := h.service.FindOne(id, uid)
	if err != nil {
		respondLookupError(c, err)
		return
	}
	response.OK(c, "ok", ToDetailResponse(*note))
}

const (
	defaultBlocksLimit = 100
	maxBlocksLimit     = 500
)

func (h *Handler) Blocks(c *gin.Context) {
	id := c.Param("id")
	uid, ok := helpers.ParseUserID(c)
	if !ok {
		return
	}

	var after *float64
	if raw := c.Query("after"); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			response.Error(c, http.StatusBadRequest, "invalid after")
			return
		}
		after = &v
	}
	limit := defaultBlocksLimit
	if raw := c.Query("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 {
			response.Error(c, http.StatusBadRequest, "invalid limit")
			return
		}
		limit = min(v, maxBlocksLimit)
	}

	rows, more, err := h.service.Blocks(id, uid, after, limit)
	if err != nil {
		respondLookupError(c, err)
		return
	}
	var next *float64
	if more {
		last := rows[len(rows)-1].Position
		next = &last
	}
	response.OK(c, "ok", gin.H{"blocks": blocks.ToResponses(rows), "hasMore": more, "nextCursor": next})
}

func (h *Handler) Create(c *gin.Context) {
	var in CreateNoteInput
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	uid, ok := helpers.ParseUserID(c)
	if !ok {
		return
	}

	note, err := h.service.Create(uid, in)
	if err != nil {
		if errors.Is(err, ErrInvalidParent) || errors.Is(err, ErrInvalidContentJSON) {
			response.Error(c, http.StatusBadRequest, err.Error())
			return
		}
		response.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	response.Created(c, "created", ToDetailResponse(*note))
}

func (h *Handler) Save(c *gin.Context) {
	id := c.Param("id")
	uid, ok := helpers.ParseUserID(c)
	if !ok {
		return
	}

	var in SaveNoteInput
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}

	note, err := h.service.Save(id, uid, in)
	if err != nil {
		respondLookupError(c, err)
		return
	}
	response.OK(c, "updated", ToDetailResponse(*note))
}

func (h *Handler) Remove(c *gin.Context) {
	id := c.Param("id")
	uid, ok := helpers.ParseUserID(c)
	if !ok {
		return
	}

	if err := h.service.Remove(id, uid); err != nil {
		respondLookupError(c, err)
		return
	}
	response.OK(c, "deleted", gin.H{"id": id})
}

func respondLookupError(c *gin.Context, err error) {
	if errors.Is(err, ErrContentJSONRequired) || errors.Is(err, blocks.ErrStale) {
		response.Error(c, http.StatusConflict, err.Error())
		return
	}
	if errors.Is(err, ErrInvalidContentJSON) {
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		response.Error(c, http.StatusNotFound, "note not found")
		return
	}
	response.Error(c, http.StatusInternalServerError, err.Error())
}

func (h *Handler) Move(c *gin.Context) {
	id := c.Param("id")
	uid, ok := helpers.ParseUserID(c)
	if !ok {
		return
	}

	var in MoveNoteInput
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.service.Move(id, uid, in); err != nil {
		if errors.Is(err, ErrInvalidMove) {
			response.Error(c, http.StatusBadRequest, err.Error())
			return
		}
		respondLookupError(c, err)
		return
	}
	response.OK(c, "moved", gin.H{"id": id})
}

func (h *Handler) SetParent(c *gin.Context) {
	id := c.Param("id")
	uid, ok := helpers.ParseUserID(c)
	if !ok {
		return
	}

	var in ParentNoteInput
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.service.SetParent(id, uid, in.ParentID); err != nil {
		if errors.Is(err, ErrInvalidParent) {
			response.Error(c, http.StatusBadRequest, err.Error())
			return
		}
		respondLookupError(c, err)
		return
	}
	response.OK(c, "updated", gin.H{"id": id})
}

func (h *Handler) SetFlags(c *gin.Context) {
	id := c.Param("id")
	uid, ok := helpers.ParseUserID(c)
	if !ok {
		return
	}

	var in FlagsNoteInput
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.service.SetFlags(id, uid, in); err != nil {
		if errors.Is(err, ErrInvalidMove) {
			response.Error(c, http.StatusBadRequest, "no flags to update")
			return
		}
		respondLookupError(c, err)
		return
	}
	response.OK(c, "updated", gin.H{"id": id})
}

func (h *Handler) SetFolder(c *gin.Context) {
	uid, ok := helpers.ParseUserID(c)
	if !ok {
		return
	}

	var in SetFolderInput
	if err := c.ShouldBindJSON(&in); err != nil {
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.service.SetFolder(uid, in); err != nil {
		respondLookupError(c, err)
		return
	}
	response.OK(c, "updated", gin.H{"ids": in.IDs})
}
