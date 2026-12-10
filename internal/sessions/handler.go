package sessions

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/example/game-platform/internal/auth"
	"github.com/example/game-platform/internal/http/response"
	"github.com/example/game-platform/internal/model"
)

type Handler struct {
	svc   *Service
	games GameReader
}

func NewHandler(svc *Service, games GameReader) *Handler {
	return &Handler{svc: svc, games: games}
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var in CreateInput
	if err := response.DecodeJSON(w, r, &in); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid_request", err.Error(), nil)
		return
	}
	created, err := h.svc.Create(r.Context(), auth.CurrentUser(r.Context()), in)
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.JSON(w, http.StatusCreated, created)
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := sessionID(w, r)
	if !ok {
		return
	}
	sess, err := h.svc.Get(r.Context(), auth.CurrentUser(r.Context()), id)
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.JSON(w, http.StatusOK, sess)
}

func (h *Handler) Complete(w http.ResponseWriter, r *http.Request) {
	id, ok := sessionID(w, r)
	if !ok {
		return
	}
	sess, err := h.svc.Complete(r.Context(), auth.CurrentUser(r.Context()), id)
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.JSON(w, http.StatusOK, sess)
}

func (h *Handler) History(w http.ResponseWriter, r *http.Request) {
	limit := intQuery(r.URL.Query().Get("limit"), 20)
	offset := intQuery(r.URL.Query().Get("offset"), 0)
	items, total, err := h.svc.History(r.Context(), auth.CurrentUser(r.Context()), limit, offset)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "internal_error", "could not load play history", nil)
		return
	}
	response.JSON(w, http.StatusOK, response.Page{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *Handler) AdminList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := AdminFilter{
		Status: q.Get("status"),
		Limit:  intQuery(q.Get("limit"), 50),
		Offset: intQuery(q.Get("offset"), 0),
	}
	if v := q.Get("userId"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			response.Error(w, http.StatusBadRequest, "invalid_id", "invalid userId", nil)
			return
		}
		f.UserID = &id
	}
	if v := q.Get("gameId"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			response.Error(w, http.StatusBadRequest, "invalid_id", "invalid gameId", nil)
			return
		}
		f.GameID = &id
	}
	items, total, err := h.svc.AdminList(r.Context(), f)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "internal_error", "could not load sessions", nil)
		return
	}
	response.JSON(w, http.StatusOK, response.Page{Items: items, Total: total, Limit: f.Limit, Offset: f.Offset})
}

func (h *Handler) AdminPreview(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "gameId"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid_id", "invalid game id", nil)
		return
	}
	game, err := h.games.ByID(r.Context(), id)
	if err != nil {
		response.Error(w, http.StatusNotFound, "not_found", "game not found", nil)
		return
	}
	created, err := h.svc.CreatePreview(r.Context(), auth.CurrentUser(r.Context()), game)
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.JSON(w, http.StatusCreated, created)
}

func (h *Handler) writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		response.Error(w, http.StatusNotFound, "not_found", "game session not found", nil)
	case errors.Is(err, ErrGameUnavailable):
		response.Error(w, http.StatusConflict, "game_unavailable", err.Error(), nil)
	case errors.Is(err, ErrForbidden):
		response.Error(w, http.StatusForbidden, "forbidden", err.Error(), nil)
	case errors.Is(err, ErrInactive):
		response.Error(w, http.StatusConflict, "session_inactive", err.Error(), nil)
	case errors.Is(err, ErrInvalidLaunch):
		response.Error(w, http.StatusUnauthorized, "invalid_launch_token", err.Error(), nil)
	default:
		response.Error(w, http.StatusInternalServerError, "internal_error", "the request could not be completed", nil)
	}
}

func sessionID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "sessionId"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid_id", "invalid session id", nil)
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

var _ = model.SessionActive
