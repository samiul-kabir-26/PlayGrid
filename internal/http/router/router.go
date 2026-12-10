package router

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/example/game-platform/internal/auth"
	"github.com/example/game-platform/internal/awards"
	"github.com/example/game-platform/internal/config"
	"github.com/example/game-platform/internal/events"
	"github.com/example/game-platform/internal/games"
	"github.com/example/game-platform/internal/gameversions"
	"github.com/example/game-platform/internal/http/middleware"
	"github.com/example/game-platform/internal/http/response"
	"github.com/example/game-platform/internal/pointspolicy"
	"github.com/example/game-platform/internal/sessions"
)

// New builds the HTTP router for the platform API, game asset host and web UI.
func New(cfg *config.Config, pool *pgxpool.Pool, authSvc *auth.Service, authH *auth.Handler,
	gamesH *games.Handler, versionsH *gameversions.Handler, sessionsH *sessions.Handler,
	eventsH *events.Handler, policiesH *pointspolicy.Handler, awardsH *awards.Handler,
	auditH http.HandlerFunc, logger *slog.Logger) http.Handler {

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.Logger(logger))
	r.Use(middleware.Recoverer(logger))
	r.Use(middleware.SecurityHeaders)
	r.Use(middleware.CORS(cfg.CORSOrigins))

	generalLimit := middleware.NewRateLimiter(240, time.Minute)
	authLimit := middleware.NewRateLimiter(20, time.Minute)
	sessionLimit := middleware.NewRateLimiter(30, time.Minute)
	eventLimit := middleware.NewRateLimiter(300, time.Minute)

	r.Get("/internal/health", func(w http.ResponseWriter, r *http.Request) {
		response.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	r.Get("/internal/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := pool.Ping(ctx); err != nil {
			response.JSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready"})
			return
		}
		response.JSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})

	r.Route("/api/v1", func(api chi.Router) {
		api.Use(generalLimit.Middleware)
		api.Get("/health", func(w http.ResponseWriter, r *http.Request) {
			response.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
		})
		api.Get("/config", func(w http.ResponseWriter, r *http.Request) {
			response.JSON(w, http.StatusOK, map[string]string{
				"iframeSandbox": cfg.IframeSandbox,
				"gameOrigin":    originOf(cfg.GamePublicURL),
			})
		})
		api.Get("/games", gamesH.ListPublic)
		api.Get("/game-categories", gamesH.Categories)
		api.Get("/games/{slug}", gamesH.GetPublic)

		api.With(authLimit.Middleware).Post("/auth/register", authH.Register)
		api.With(authLimit.Middleware).Post("/auth/login", authH.Login)

		// Event ingestion is authenticated by the per-session launch token,
		// not a user Bearer token.
		api.With(eventLimit.Middleware).Post("/game-sessions/{sessionId}/events", eventsH.Ingest)

		api.Group(func(private chi.Router) {
			private.Use(authSvc.Middleware(logger))
			private.Get("/me", authH.Me)
			private.Get("/me/game-history", sessionsH.History)
			private.With(sessionLimit.Middleware).Post("/game-sessions", sessionsH.Create)
			private.Get("/game-sessions/{sessionId}", sessionsH.Get)
			private.Post("/game-sessions/{sessionId}/complete", sessionsH.Complete)
			private.Get("/game-sessions/{sessionId}/awards", awardsH.ForSession)
		})

		api.Route("/admin", func(admin chi.Router) {
			admin.Use(authSvc.Middleware(logger))
			admin.Use(auth.RequireRole(auth.AdminRoles...))

			admin.Get("/games", gamesH.AdminList)
			admin.Get("/games/{gameId}", gamesH.AdminGet)
			admin.Get("/games/{gameId}/versions", versionsH.List)
			admin.Get("/games/{gameId}/versions/{versionId}", versionsH.Get)
			admin.Get("/games/{gameId}/points-policy", policiesH.Get)
			admin.Get("/games/{gameId}/points-policy/history", policiesH.History)
			admin.Get("/game-sessions", sessionsH.AdminList)
			admin.Get("/game-events", eventsH.AdminList)
			admin.Get("/points-awards", awardsH.AdminList)
			admin.HandleFunc("/audit-logs", auditH)

			admin.Group(func(editor chi.Router) {
				editor.Use(auth.RequireRole(auth.EditorialRoles...))
				editor.Post("/games/{gameId}/preview-sessions", sessionsH.AdminPreview)
				editor.Post("/games", gamesH.AdminCreate)
				editor.Patch("/games/{gameId}", gamesH.AdminUpdate)
				editor.Post("/games/{gameId}/versions", versionsH.Upload)
				editor.Post("/games/{gameId}/validate", versionsH.Validate)
				editor.Post("/games/{gameId}/submit-review", gamesH.SubmitReview)
				editor.Put("/games/{gameId}/points-policy", policiesH.Put)
			})

			admin.Group(func(review chi.Router) {
				review.Use(auth.RequireRole(auth.ReviewRoles...))
				review.Post("/games/{gameId}/publish", gamesH.Publish)
				review.Post("/games/{gameId}/unpublish", gamesH.Unpublish)
				review.Post("/games/{gameId}/archive", gamesH.Archive)
			})
		})
	})

	// Immutable game assets. These are served without user auth so a
	// sandboxed iframe can load them; bundle IDs are unguessable UUIDs.
	r.Get("/game-assets/{gameID}/{versionID}/*", versionsH.ServeAsset)

	serveStatic(r, cfg)
	return r
}

func serveStatic(r chi.Router, cfg *config.Config) {
	web := cfg.WebDir
	page := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			p := filepath.Join(web, name)
			if _, err := os.Stat(p); err != nil {
				response.Error(w, http.StatusNotFound, "not_found", "page not found", nil)
				return
			}
			w.Header().Set("Content-Security-Policy", contentSecurityPolicy(cfg.GamePublicURL))
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFile(w, r, p)
		}
	}
	r.Get("/", page("index.html"))
	r.Get("/login", page("login.html"))
	r.Get("/play/{slug}", page("player.html"))
	r.Get("/preview", page("preview.html"))
	r.Get("/admin", page("admin.html"))

	assets := http.FileServer(http.Dir(filepath.Join(web, "assets")))
	r.Handle("/assets/*", http.StripPrefix("/assets/", cacheStatic(assets)))
	sdk := http.FileServer(http.Dir(cfg.SDKScriptDir))
	r.Handle("/sdk/*", http.StripPrefix("/sdk/", cacheStatic(sdk)))

	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		response.Error(w, http.StatusNotFound, "not_found", "resource not found", nil)
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		response.Error(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed", nil)
	})
}

func cacheStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

// originOf returns scheme://host for an absolute URL, or "" for a relative
// base such as the default /game-assets path.
func originOf(raw string) string {
	i := strings.Index(raw, "://")
	if i < 0 {
		return ""
	}
	rest := raw[i+3:]
	if j := strings.IndexByte(rest, '/'); j >= 0 {
		rest = rest[:j]
	}
	return raw[:i+3] + rest
}

func contentSecurityPolicy(gameBase string) string {
	frame := "'self'"
	if origin := originOf(gameBase); origin != "" {
		frame += " " + origin
	}
	return "default-src 'self'; " +
		"img-src 'self' data: https:; " +
		"style-src 'self' 'unsafe-inline'; " +
		"script-src 'self'; " +
		"connect-src 'self'; " +
		"frame-src " + frame + "; " +
		"base-uri 'none'; object-src 'none'; form-action 'self'"
}
