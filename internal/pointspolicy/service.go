package pointspolicy

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/example/game-platform/internal/audit"
	"github.com/example/game-platform/internal/model"
)

var ErrGameNotFound = errors.New("game not found")

type GameReader interface {
	ByID(ctx context.Context, id uuid.UUID) (*model.Game, error)
}

type Service struct {
	repo  *Repository
	games GameReader
	audit *audit.Service
}

func NewService(repo *Repository, games GameReader, auditSvc *audit.Service) *Service {
	return &Service{repo: repo, games: games, audit: auditSvc}
}

// Replace creates a new active policy version from a validated configuration.
func (s *Service) Replace(ctx context.Context, actor *model.User, gameID uuid.UUID, cfg model.PolicyConfig, ip string) (*model.PointsPolicy, error) {
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid policy: %w", err)
	}
	game, err := s.games.ByID(ctx, gameID)
	if err != nil {
		return nil, ErrGameNotFound
	}
	p := &model.PointsPolicy{
		GameID:        gameID,
		Enabled:       cfg.Enabled,
		Configuration: cfg,
	}
	if actor != nil {
		p.CreatedBy = &actor.ID
	}
	if err := s.repo.CreateVersion(ctx, p); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, actor, "game.points_policy_updated", "game_points_policy", p.ID.String(), nil, p, ip)
	_ = game
	return p, nil
}

func (s *Service) Active(ctx context.Context, gameID uuid.UUID) (*model.PointsPolicy, error) {
	return s.repo.ActiveForGame(ctx, gameID)
}

func (s *Service) History(ctx context.Context, gameID uuid.UUID) ([]model.PointsPolicy, error) {
	return s.repo.History(ctx, gameID)
}
