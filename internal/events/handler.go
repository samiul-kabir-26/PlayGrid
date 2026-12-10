package events

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/example/game-platform/internal/http/response"
	"github.com/example/game-platform/internal/model"
	"github.com/example/game-platform/internal/sessions"
)

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Ingest(w http.ResponseWriter, r *http.Request) {
	sessionID, err := uuid.Parse(chi.URLParam(r, "sessionId"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid_id", "invalid session id", nil)
		return
	}
	token := r.Header.Get("X-Launch-Token")
	if token == "" {
		token, _ = strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	if token == "" {
		response.Error(w, http.StatusUnauthorized, "unauthorized", "a launch token is required", nil)
		return
	}
	var in EventInput
	if err := response.DecodeJSON(w, r, &in); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid_request", err.Error(), nil)
		return
	}
	res, err := h.svc.Ingest(r.Context(), sessionID, token, in)
	if err != nil {
		switch {
		case errors.Is(err, sessions.ErrInvalidLaunch):
			response.Error(w, http.StatusUnauthorized, "invalid_launch_token", "invalid or expired launch token", nil)
		case errors.Is(err, sessions.ErrInactive):
			response.Error(w, http.StatusConflict, "session_inactive", "game session is not active", nil)
		case errors.Is(err, ErrInactive):
			response.Error(w, http.StatusConflict, "session_inactive", "game session is not active", nil)
		case errors.Is(err, ErrSequenceTaken):
			response.Error(w, http.StatusConflict, "sequence_conflict", "event sequence was already used", nil)
		case errors.Is(err, ErrEventLimit):
			response.Error(w, http.StatusTooManyRequests, "event_limit_reached", "this session has reached its event limit", nil)
		case errors.Is(err, ErrRejected):
			response.Error(w, http.StatusUnprocessableEntity, "event_rejected", err.Error(), nil)
		case errors.Is(err, ErrInvalidEvent):
			response.Error(w, http.StatusBadRequest, "invalid_event", err.Error(), nil)
		default:
			response.Error(w, http.StatusInternalServerError, "internal_error", "could not process event", nil)
		}
		return
	}
	status := http.StatusCreated
	if res.Duplicate {
		status = http.StatusOK
	}
	response.JSON(w, status, res)
}

func (h *Handler) AdminList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := AdminFilter{
		EventType: q.Get("eventType"),
		Limit:     intQuery(q.Get("limit"), 50),
		Offset:    intQuery(q.Get("offset"), 0),
	}
	if v := q.Get("sessionId"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			response.Error(w, http.StatusBadRequest, "invalid_id", "invalid sessionId", nil)
			return
		}
		f.SessionID = &id
	}
	items, total, err := h.svc.AdminList(r.Context(), f)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "internal_error", "could not load events", nil)
		return
	}
	response.JSON(w, http.StatusOK, response.Page{Items: items, Total: total, Limit: f.Limit, Offset: f.Offset})
}

func (h *Handler) ListForSession(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "sessionId"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid_id", "invalid session id", nil)
		return
	}
	items, err := h.svc.ListBySession(r.Context(), id)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "internal_error", "could not load events", nil)
		return
	}
	response.JSON(w, http.StatusOK, map[string]interface{}{"items": items})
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

var _ = model.OutboxPending
