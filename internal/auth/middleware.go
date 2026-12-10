package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/example/game-platform/internal/http/response"
	"github.com/example/game-platform/internal/model"
)

type userCtxKey struct{}

// Middleware authenticates a Bearer access token and loads the current user
// from the database so revoked or changed roles take effect immediately.
func (s *Service) Middleware(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if user := userFromContext(r.Context()); user != nil {
				next.ServeHTTP(w, r)
				return
			}
			header := r.Header.Get("Authorization")
			token, ok := strings.CutPrefix(header, "Bearer ")
			if !ok || strings.TrimSpace(token) == "" {
				response.Error(w, http.StatusUnauthorized, "unauthorized", "a Bearer access token is required", nil)
				return
			}
			claims, err := s.tokens.Verify(strings.TrimSpace(token))
			if err != nil || claims.Type != "access" {
				response.Error(w, http.StatusUnauthorized, "unauthorized", "invalid or expired access token", nil)
				return
			}
			user, err := s.repo.ByID(r.Context(), claims.Subject)
			if err != nil {
				if errors.Is(err, ErrNotFound) {
					response.Error(w, http.StatusUnauthorized, "unauthorized", "account no longer exists", nil)
					return
				}
				logger.Error("load authenticated user", "error", err)
				response.Error(w, http.StatusInternalServerError, "internal_error", "internal server error", nil)
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userCtxKey{}, user)))
		})
	}
}

// RequireRole allows only the listed roles.
func RequireRole(roles ...string) func(http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, r := range roles {
		allowed[r] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user := userFromContext(r.Context())
			if user == nil {
				response.Error(w, http.StatusUnauthorized, "unauthorized", "authentication required", nil)
				return
			}
			if !allowed[user.Role] {
				response.Error(w, http.StatusForbidden, "forbidden", "you do not have permission to perform this action", nil)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func userFromContext(ctx context.Context) *model.User {
	u, _ := ctx.Value(userCtxKey{}).(*model.User)
	return u
}

// CurrentUser returns the authenticated user attached by Middleware.
func CurrentUser(ctx context.Context) *model.User { return userFromContext(ctx) }

// AdminRoles are the roles that may access the admin API surface.
var AdminRoles = []string{model.RoleSuperAdmin, model.RoleGameAdmin, model.RoleGameReview, model.RoleAnalyst}

// EditorialRoles may create and change games.
var EditorialRoles = []string{model.RoleSuperAdmin, model.RoleGameAdmin}

// ReviewRoles may approve and publish.
var ReviewRoles = []string{model.RoleSuperAdmin, model.RoleGameAdmin, model.RoleGameReview}
