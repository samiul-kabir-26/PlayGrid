package audit

import (
	"net/http"
	"strconv"

	"github.com/example/game-platform/internal/http/response"
)

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	items, total, err := h.svc.List(r.Context(), limit, offset)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "internal_error", "could not load audit logs", nil)
		return
	}
	if limit <= 0 {
		limit = 50
	}
	response.JSON(w, http.StatusOK, response.Page{Items: items, Total: total, Limit: limit, Offset: offset})
}
