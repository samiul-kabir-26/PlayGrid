package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/example/game-platform/internal/audit"
	"github.com/example/game-platform/internal/auth"
	"github.com/example/game-platform/internal/awards"
	"github.com/example/game-platform/internal/config"
	"github.com/example/game-platform/internal/db"
	"github.com/example/game-platform/internal/events"
	"github.com/example/game-platform/internal/games"
	"github.com/example/game-platform/internal/gameversions"
	"github.com/example/game-platform/internal/http/middleware"
	"github.com/example/game-platform/internal/http/router"
	"github.com/example/game-platform/internal/pointsengine"
	"github.com/example/game-platform/internal/pointspolicy"
	"github.com/example/game-platform/internal/sessions"
	"github.com/example/game-platform/internal/storage"
	"github.com/example/game-platform/internal/worker"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	level := slog.LevelInfo
	if cfg.LogLevel == "debug" {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)
	middleware.SetTrustedProxy(cfg.TrustedProxy)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool, logger); err != nil {
		return err
	}

	store, err := storage.NewLocalStore(cfg.GameStorageDir)
	if err != nil {
		return err
	}

	tokens := auth.NewTokenManager(cfg.JWTSecret)
	userRepo := auth.NewRepository(pool)
	authSvc := auth.NewService(userRepo, tokens, cfg.AccessTokenTTL)
	if err := authSvc.EnsureBootstrapAdmin(ctx, cfg.BootstrapEmail, cfg.BootstrapPassword); err != nil {
		return err
	}

	auditSvc := audit.NewService(pool, logger)

	gamesRepo := games.NewRepository(pool)
	versionsRepo := gameversions.NewRepository(pool)
	policyRepo := pointspolicy.NewRepository(pool)

	gamesSvc := games.NewService(gamesRepo, versionsRepo, auditSvc)
	versionsSvc := gameversions.NewService(versionsRepo, gamesRepo, store, auditSvc,
		gameversions.Limits{
			MaxExtractBytes: cfg.MaxExtractBytes,
			MaxEntries:      cfg.MaxZipEntries,
			MaxCompression:  250,
		}, logger)
	policySvc := pointspolicy.NewService(policyRepo, gamesRepo, auditSvc)
	sessionSvc := sessions.NewService(sessions.NewRepository(pool), gamesRepo, versionsRepo, policyRepo,
		tokens, cfg.SessionTTL, cfg.LaunchTokenTTL, cfg.MaxEventsPerSession, cfg.GamePublicURL)
	eventsRepo := events.NewRepository(pool)
	eventsSvc := events.NewService(eventsRepo, sessionSvc, logger)
	awardsRepo := awards.NewRepository(pool)

	var engine pointsengine.Client
	if cfg.PointsEngineURL == "" {
		logger.Warn("POINTS_ENGINE_URL is not set: using the development points client")
		engine = pointsengine.NewDevClient(logger)
	} else {
		engine = pointsengine.NewHTTPClient(cfg.PointsEngineURL, cfg.PointsEnginePath,
			cfg.PointsEngineToken, cfg.PointsEngineTimeout)
	}
	awardWorker := awards.NewWorker(awardsRepo, engine, logger, cfg.MaxAwardAttempts)

	authH := auth.NewHandler(authSvc)
	gamesH := games.NewHandler(gamesSvc, cfg.GamePublicURL)
	versionsH := gameversions.NewHandler(versionsSvc, versionsRepo, store, cfg.MaxUploadBytes, cfg.PlatformOrigin)
	sessionsH := sessions.NewHandler(sessionSvc, gamesRepo)
	eventsH := events.NewHandler(eventsSvc)
	policiesH := pointspolicy.NewHandler(policySvc)
	awardsH := awards.NewHandler(awardsRepo, sessionSvc)
	auditH := audit.NewHandler(auditSvc)

	handler := router.New(cfg, pool, authSvc, authH, gamesH, versionsH, sessionsH,
		eventsH, policiesH, awardsH, auditH.List, logger)

	runner := &worker.Runner{
		Awards:   awardWorker,
		Sessions: sessionSvc,
		Logger:   logger,
		Interval: cfg.WorkerInterval,
	}
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		runner.Run(ctx)
	}()

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       120 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("game platform API listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	select {
	case err := <-serverErr:
		stop()
		<-workerDone
		return err
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("http shutdown", "error", err)
	}
	select {
	case <-workerDone:
	case <-time.After(20 * time.Second):
		logger.Warn("worker shutdown timed out")
	}
	return nil
}
