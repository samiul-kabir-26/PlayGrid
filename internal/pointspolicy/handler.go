package pointspolicy

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/example/game-platform/internal/auth"
	"github.com/example/game-platform/internal/http/middleware"
	"github.com/example/game-platform/internal/http/response"
	"github.com/example/game-platform/internal/model"
)

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	gameID, ok := policyGameID(w, r)
	if !ok {
		return
	}
	p, err := h.svc.Active(r.Context(), gameID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			response.JSON(w, http.StatusOK, map[string]interface{}{
				"policy": nil,
				"configuration": model.PolicyConfig{
					Enabled:       false,
					EventMappings: []model.EventMapping{},
				},
			})
			return
		}
		response.Error(w, http.StatusInternalServerError, "internal_error", "could not load points policy", nil)
		return
	}
	response.JSON(w, http.StatusOK, map[string]interface{}{"policy": p})
}

func (h *Handler) History(w http.ResponseWriter, r *http.Request) {
	gameID, ok := policyGameID(w, r)
	if !ok {
		return
	}
	items, err := h.svc.History(r.Context(), gameID)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "internal_error", "could not load policy history", nil)
		return
	}
	response.JSON(w, http.StatusOK, map[string]interface{}{"items": items})
}

func (h *Handler) Put(w http.ResponseWriter, r *http.Request) {
	gameID, ok := policyGameID(w, r)
	if !ok {
		return
	}
	var cfg model.PolicyConfig
	if err := response.DecodeJSON(w, r, &cfg); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid_request", err.Error(), nil)
		return
	}
	p, err := h.svc.Replace(r.Context(), auth.CurrentUser(r.Context()), gameID, cfg, middleware.ClientIP(r))
	if err != nil {
		if errors.Is(err, ErrGameNotFound) {
			response.Error(w, http.StatusNotFound, "not_found", "game not found", nil)
			return
		}
		response.Error(w, http.StatusBadRequest, "invalid_policy", err.Error(), nil)
		return
	}
	response.JSON(w, http.StatusOK, p)
}

func policyGameID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "gameId"))
	if err != nil {
		response.Error(w, http.StatusBadRequest, "invalid_id", "invalid game id", nil)
		return uuid.Nil, false
	}
	return id, true
}
