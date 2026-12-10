package auth

import (
	"errors"
	"net/http"

	"github.com/example/game-platform/internal/http/response"
)

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var in RegisterInput
	if err := response.DecodeJSON(w, r, &in); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid_request", err.Error(), nil)
		return
	}
	res, err := h.svc.Register(r.Context(), in)
	if err != nil {
		switch {
		case errors.Is(err, ErrEmailTaken):
			response.Error(w, http.StatusConflict, "email_taken", err.Error(), nil)
		case errors.Is(err, ErrInvalidInput):
			response.Error(w, http.StatusBadRequest, "invalid_input", err.Error(), nil)
		default:
			response.Error(w, http.StatusInternalServerError, "internal_error", "could not create account", nil)
		}
		return
	}
	response.JSON(w, http.StatusCreated, res)
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var in LoginInput
	if err := response.DecodeJSON(w, r, &in); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid_request", err.Error(), nil)
		return
	}
	res, err := h.svc.Login(r.Context(), in)
	if err != nil {
		if errors.Is(err, ErrInvalidCredentials) {
			response.Error(w, http.StatusUnauthorized, "invalid_credentials", "invalid email or password", nil)
			return
		}
		response.Error(w, http.StatusInternalServerError, "internal_error", "could not sign in", nil)
		return
	}
	response.JSON(w, http.StatusOK, res)
}

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	user := CurrentUser(r.Context())
	if user == nil {
		response.Error(w, http.StatusUnauthorized, "unauthorized", "authentication required", nil)
		return
	}
	response.JSON(w, http.StatusOK, user)
}
