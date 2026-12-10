package games

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/example/game-platform/internal/auth"
	"github.com/example/game-platform/internal/http/middleware"
	"github.com/example/game-platform/internal/http/response"
	"github.com/example/game-platform/internal/model"
)

type Handler struct {
	svc       *Service
	assetBase string
}

func NewHandler(svc *Service, assetBase string) *Handler {
	return &Handler{svc: svc, assetBase: assetBase}
}

type gameDetail struct {
	Game    *model.Game        `json:"game"`
	Version *model.GameVersion `json:"version"`
	GameURL string             `json:"gameUrl"`
}

func (h *Handler) ListPublic(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := ListFilter{
		Search:    strings.TrimSpace(q.Get("q")),
		Category:  strings.TrimSpace(q.Get("category")),
		Published: true,
		Limit:     intQuery(q.Get("limit"), 24),
		Offset:    intQuery(q.Get("offset"), 0),
	}
	if v := q.Get("featured"); v == "true" || v == "false" {
		b := v == "true"
		f.Featured = &b
	}
	items, total, err := h.svc.List(r.Context(), f)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "internal_error", "could not load games", nil)
		return
	}
	response.JSON(w, http.StatusOK, response.Page{Items: items, Total: total, Limit: f.Limit, Offset: f.Offset})
}

func (h *Handler) GetPublic(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	g, v, err := h.svc.GetPublicDetail(r.Context(), slug)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			response.Error(w, http.StatusNotFound, "not_found", "game not found", nil)
			return
		}
		response.Error(w, http.StatusInternalServerError, "internal_error", "could not load game", nil)
		return
	}
	response.JSON(w, http.StatusOK, gameDetail{
		Game:    g,
		Version: v,
		GameURL: h.assetURL(g.ID.String(), v.ID.String(), v.EntryPath),
	})
}

func (h *Handler) Categories(w http.ResponseWriter, r *http.Request) {
	cats, err := h.svc.Categories(r.Context())
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "internal_error", "could not load categories", nil)
		return
	}
	response.JSON(w, http.StatusOK, map[string]interface{}{"items": cats})
}

// Admin

func (h *Handler) AdminCreate(w http.ResponseWriter, r *http.Request) {
	var in Input
	if err := response.DecodeJSON(w, r, &in); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid_request", err.Error(), nil)
		return
	}
	g, err := h.svc.Create(r.Context(), auth.CurrentUser(r.Context()), in, middleware.ClientIP(r))
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	response.JSON(w, http.StatusCreated, g)
}

func (h *Handler) AdminList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := ListFilter{
		Search:   strings.TrimSpace(q.Get("q")),
		Status:   strings.TrimSpace(q.Get("status")),
		Category: strings.TrimSpace(q.Get("category")),
		Limit:    intQuery(q.Get("limit"), 50),
		Offset:   intQuery(q.Get("offset"), 0),
	}
	items, total, err := h.svc.List(r.Context(), f)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "internal_error", "could not load games", nil)
		return
	}
	response.JSON(w, http.StatusOK, response.Page{Items: items, Total: total, Limit: f.Limit, Offset: f.Offset})
}

func (h *Handler) AdminGet(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "gameId")
	if !ok {
		return
	}
	g, err := h.svc.Get(r.Context(), id)
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	response.JSON(w, http.StatusOK, g)
}

func (h *Handler) AdminUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "gameId")
	if !ok {
		return
	}
	var in Input
	if err := response.DecodeJSON(w, r, &in); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid_request", err.Error(), nil)
		return
	}
	g, err := h.svc.Update(r.Context(), auth.CurrentUser(r.Context()), id, in, middleware.ClientIP(r))
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	response.JSON(w, http.StatusOK, g)
}

func (h *Handler) SubmitReview(w http.ResponseWriter, r *http.Request) {
	h.action(w, r, h.svc.SubmitReview)
}

func (h *Handler) Publish(w http.ResponseWriter, r *http.Request) {
	h.action(w, r, h.svc.Publish)
}

func (h *Handler) Unpublish(w http.ResponseWriter, r *http.Request) {
	h.action(w, r, h.svc.Unpublish)
}

func (h *Handler) Archive(w http.ResponseWriter, r *http.Request) {
	h.action(w, r, h.svc.Archive)
}

func (h *Handler) action(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, actor *model.User, id uuid.UUID, ip string) (*model.Game, error)) {
	id, ok := pathUUID(w, r, "gameId")
	if !ok {
		return
	}
	g, err := fn(r.Context(), auth.CurrentUser(r.Context()), id, middleware.ClientIP(r))
	if err != nil {
		h.writeServiceError(w, err)
		return
	}
	response.JSON(w, http.StatusOK, g)
}

func (h *Handler) writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		response.Error(w, http.StatusNotFound, "not_found", "game not found", nil)
	case errors.Is(err, ErrInvalid):
		response.Error(w, http.StatusBadRequest, "invalid_input", err.Error(), nil)
	case errors.Is(err, ErrSlugTaken):
		response.Error(w, http.StatusConflict, "slug_taken", err.Error(), nil)
	case errors.Is(err, ErrConflict):
		response.Error(w, http.StatusConflict, "invalid_transition", err.Error(), nil)
	default:
		response.Error(w, http.StatusInternalServerError, "internal_error", "the request could not be completed", nil)
	}
}

func (h *Handler) assetURL(gameID, versionID, entry string) string {
	base := h.assetBase
	if base == "" {
		base = "/game-assets"
	}
	return strings.TrimRight(base, "/") + "/" + gameID + "/" + versionID + "/" + entry
}

func pathUUID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid_id", "invalid identifier", nil)
		return uuid.Nil, false
	}
	return id, true
}

func intQuery(v string, def int) int {
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}
