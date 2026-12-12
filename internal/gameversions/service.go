package gameversions

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/example/game-platform/internal/audit"
	"github.com/example/game-platform/internal/model"
	"github.com/example/game-platform/internal/storage"
)

var (
	ErrInvalidBundle = errors.New("the game bundle failed validation")
	ErrVersionTaken  = errors.New("that version already exists for this game")
	ErrNotAllowed    = errors.New("game is not in a state that accepts a new version")
)

// BundleError carries the individual validation failures for API responses.
type BundleError struct {
	Errors []string `json:"errors"`
}

func (e *BundleError) Error() string {
	return "the game bundle failed validation: " + strings.Join(e.Errors, "; ")
}

func (e *BundleError) Unwrap() error { return ErrInvalidBundle }

// GameAccessor is the slice of the games module that version management needs.
type GameAccessor interface {
	ByID(ctx context.Context, id uuid.UUID) (*model.Game, error)
	SetStatus(ctx context.Context, id uuid.UUID, status string) error
}

type Service struct {
	repo   *Repository
	games  GameAccessor
	store  storage.Store
	audit  *audit.Service
	limits Limits
	logger *slog.Logger
}

func NewService(repo *Repository, games GameAccessor, store storage.Store, auditSvc *audit.Service, limits Limits, logger *slog.Logger) *Service {
	return &Service{repo: repo, games: games, store: store, audit: auditSvc, limits: limits, logger: logger}
}

// Upload validates an uploaded ZIP and, when valid, installs it as an
// immutable READY version. Invalid bundles are never installed.
func (s *Service) Upload(ctx context.Context, actor *model.User, gameID uuid.UUID, zipPath string, zipSize int64, checksum, ip string) (*model.GameVersion, error) {
	game, err := s.games.ByID(ctx, gameID)
	if err != nil {
		return nil, err
	}
	switch game.Status {
	case model.GameDraft, model.GameUploaded, model.GameRejected, model.GameConfiguration, model.GameUnpublished:
	default:
		return nil, fmt.Errorf("%w: current status is %s", ErrNotAllowed, game.Status)
	}

	validation, err := ValidateBundle(zipPath, s.limits)
	if err != nil {
		return nil, &BundleError{Errors: []string{err.Error()}}
	}
	if !validation.Valid() {
		// Record the rejection on the game so admins see it in the lifecycle.
		if game.Status == model.GameDraft || game.Status == model.GameUploaded {
			_ = s.games.SetStatus(ctx, game.ID, model.GameRejected)
		}
		s.audit.Record(ctx, actor, "game.version_rejected", "game", game.ID.String(), nil, validation.Errors, ip)
		return nil, &BundleError{Errors: validation.Errors}
	}
	if validation.Manifest.GameID != game.Slug {
		msg := fmt.Sprintf("manifest gameId %q does not match the game slug %q", validation.Manifest.GameID, game.Slug)
		return nil, &BundleError{Errors: []string{msg}}
	}

	versionID := uuid.New()
	prefix := game.ID.String() + "/" + versionID.String()
	if err := s.store.Install(ctx, prefix, zipPath); err != nil {
		return nil, fmt.Errorf("install game bundle: %w", err)
	}

	v := &model.GameVersion{
		ID:               versionID,
		GameID:           game.ID,
		Version:          validation.Manifest.Version,
		Manifest:         validation.Manifest.Map(),
		StoragePrefix:    prefix,
		EntryPath:        validation.EntryPath,
		Checksum:         checksum,
		SizeBytes:        zipSize,
		Status:           model.VersionReady,
		ValidationErrors: []string{},
		SDKVersion:       validation.Manifest.IntegrationSDK,
		CreatedBy:        actorID(actor),
	}
	if err := s.repo.Create(ctx, v); err != nil {
		_ = s.store.Remove(ctx, prefix) // do not leave orphaned bundles
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrVersionTaken
		}
		return nil, err
	}

	newStatus := model.GameConfiguration
	if game.Status == model.GameConfiguration {
		newStatus = model.GameConfiguration
	}
	if err := s.games.SetStatus(ctx, game.ID, newStatus); err != nil {
		s.logger.Error("set game status after upload", "error", err, "game_id", game.ID)
	}
	s.audit.Record(ctx, actor, "game.version_uploaded", "game_version", v.ID.String(), nil, v, ip)
	return v, nil
}

// ValidateLatest re-checks the newest stored version without re-uploading.
func (s *Service) ValidateLatest(ctx context.Context, actor *model.User, gameID uuid.UUID, ip string) (*model.GameVersion, error) {
	versions, err := s.repo.ListByGame(ctx, gameID)
	if err != nil {
		return nil, err
	}
	if len(versions) == 0 {
		return nil, fmt.Errorf("%w: no version has been uploaded", ErrInvalidBundle)
	}
	v := &versions[0]
	var problems []string
	f, _, err := s.store.Open(ctx, v.StoragePrefix, "game-manifest.json")
	if err != nil {
		problems = append(problems, "stored bundle is missing game-manifest.json")
	} else {
		body, readErr := io.ReadAll(io.LimitReader(f, 64<<10))
		f.Close()
		if readErr != nil {
			problems = append(problems, "could not read stored manifest")
		} else if m, parseErr := model.ParseManifest(body); parseErr != nil {
			problems = append(problems, parseErr.Error())
		} else {
			v.EntryPath = m.Entry
		}
	}
	if v.EntryPath != "" {
		f, _, err := s.store.Open(ctx, v.StoragePrefix, v.EntryPath)
		if err != nil {
			problems = append(problems, "entry document is missing from the stored bundle")
		} else {
			f.Close()
		}
	}
	if len(problems) == 0 {
		v.Status = model.VersionReady
	} else {
		v.Status = model.VersionRejected
	}
	v.ValidationErrors = problems
	if err := s.repo.FinishValidation(ctx, v); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, actor, "game.version_validated", "game_version", v.ID.String(), nil, v, ip)
	return v, nil
}

func (s *Service) ListVersions(ctx context.Context, gameID uuid.UUID) ([]model.GameVersion, error) {
	return s.repo.ListByGame(ctx, gameID)
}

func (s *Service) GetVersion(ctx context.Context, id uuid.UUID) (*model.GameVersion, error) {
	return s.repo.ByID(ctx, id)
}

func actorID(actor *model.User) *uuid.UUID {
	if actor == nil {
		return nil
	}
	return &actor.ID
}
