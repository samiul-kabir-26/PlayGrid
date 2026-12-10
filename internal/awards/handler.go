package awards

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/example/game-platform/internal/auth"
	"github.com/example/game-platform/internal/http/response"
	"github.com/example/game-platform/internal/sessions"
)

type Handler struct {
	repo     *Repository
	sessions *sessions.Service
}

func NewHandler(repo *Repository, sessionSvc *sessions.Service) *Handler {
	return &Handler{repo: repo, sessions: sessionSvc}
}

// ForSession returns point-award status for a session to its owner.
func (h *Handler) ForSession(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "sessionId"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid_id", "invalid session id", nil)
		return
	}
	sess, err := h.sessions.Get(r.Context(), auth.CurrentUser(r.Context()), id)
	if err != nil {
		response.Error(w, http.StatusNotFound, "not_found", "game session not found", nil)
		return
	}
	items, err := h.repo.ListBySession(r.Context(), sess.ID)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "internal_error", "could not load awards", nil)
		return
	}
	response.JSON(w, http.StatusOK, map[string]interface{}{"items": items})
}

func (h *Handler) AdminList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := AdminFilter{
		Status: q.Get("status"),
		Limit:  intQuery(q.Get("limit"), 50),
		Offset: intQuery(q.Get("offset"), 0),
	}
	if v := q.Get("gameId"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			response.Error(w, http.StatusBadRequest, "invalid_id", "invalid gameId", nil)
			return
		}
		f.GameID = &id
	}
	if v := q.Get("sessionId"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			response.Error(w, http.StatusBadRequest, "invalid_id", "invalid sessionId", nil)
			return
		}
		f.SessionID = &id
	}
	items, total, err := h.repo.AdminList(r.Context(), f)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "internal_error", "could not load awards", nil)
		return
	}
	response.JSON(w, http.StatusOK, response.Page{Items: items, Total: total, Limit: f.Limit, Offset: f.Offset})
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
