package games

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/example/game-platform/internal/audit"
	"github.com/example/game-platform/internal/model"
)

var (
	ErrInvalid   = errors.New("invalid game metadata")
	ErrConflict  = errors.New("game cannot change to that state")
	ErrSlugTaken = errors.New("that slug is already in use")
	slugPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$`)
)

// VersionAccessor exposes the read-only version queries publishing needs.
type VersionAccessor interface {
	LatestReady(ctx context.Context, gameID uuid.UUID) (*model.GameVersion, error)
	ByID(ctx context.Context, id uuid.UUID) (*model.GameVersion, error)
}

type Service struct {
	repo     *Repository
	versions VersionAccessor
	audit    *audit.Service
}

func NewService(repo *Repository, versions VersionAccessor, auditSvc *audit.Service) *Service {
	return &Service{repo: repo, versions: versions, audit: auditSvc}
}

// Input is used for both create and partial update.
type Input struct {
	Name                  *string   `json:"name"`
	Slug                  *string   `json:"slug"`
	ShortDescription      *string   `json:"shortDescription"`
	Description           *string   `json:"description"`
	CategoryID            *string   `json:"categoryId"`
	ThumbnailURL          *string   `json:"thumbnailUrl"`
	Developer             *string   `json:"developer"`
	AgeRating             *string   `json:"ageRating"`
	Orientation           *string   `json:"orientation"`
	Instructions          *string   `json:"instructions"`
	EstimatedPlayDuration *string   `json:"estimatedPlayDuration"`
	Tags                  *[]string `json:"tags"`
	IsFeatured            *bool     `json:"isFeatured"`
	SortOrder             *int      `json:"sortOrder"`
}

func (s *Service) Create(ctx context.Context, actor *model.User, in Input, ip string) (*model.Game, error) {
	if in.Name == nil || strings.TrimSpace(*in.Name) == "" {
		return nil, fmt.Errorf("%w: name is required", ErrInvalid)
	}
	if in.Slug == nil {
		return nil, fmt.Errorf("%w: slug is required", ErrInvalid)
	}
	slug := strings.ToLower(strings.TrimSpace(*in.Slug))
	if !slugPattern.MatchString(slug) {
		return nil, fmt.Errorf("%w: slug must be lowercase letters, digits and hyphens (3-64 chars)", ErrInvalid)
	}
	g := &model.Game{
		Name:        strings.TrimSpace(*in.Name),
		Slug:        slug,
		Status:      model.GameDraft,
		Tags:        []string{},
		Orientation: "either",
	}
	if actor != nil {
		g.CreatedBy = &actor.ID
	}
	applyInput(g, in)
	if err := validateGame(g); err != nil {
		return nil, err
	}
	if g.CategoryID != nil {
		ok, err := s.repo.CategoryByID(ctx, *g.CategoryID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("%w: category does not exist", ErrInvalid)
		}
	}
	if err := s.repo.Create(ctx, g); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrSlugTaken
		}
		return nil, err
	}
	s.audit.Record(ctx, actor, "game.created", "game", g.ID.String(), nil, g, ip)
	return g, nil
}

func (s *Service) Update(ctx context.Context, actor *model.User, id uuid.UUID, in Input, ip string) (*model.Game, error) {
	g, err := s.repo.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	before := *g
	applyInput(g, in)
	if err := validateGame(g); err != nil {
		return nil, err
	}
	if g.CategoryID != nil {
		ok, err := s.repo.CategoryByID(ctx, *g.CategoryID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("%w: category does not exist", ErrInvalid)
		}
	}
	if err := s.repo.Update(ctx, g); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrSlugTaken
		}
		return nil, err
	}
	s.audit.Record(ctx, actor, "game.updated", "game", g.ID.String(), &before, g, ip)
	return s.repo.ByID(ctx, id)
}

func applyInput(g *model.Game, in Input) {
	if in.Name != nil {
		g.Name = strings.TrimSpace(*in.Name)
	}
	if in.Slug != nil {
		g.Slug = strings.ToLower(strings.TrimSpace(*in.Slug))
	}
	if in.ShortDescription != nil {
		g.ShortDescription = strings.TrimSpace(*in.ShortDescription)
	}
	if in.Description != nil {
		g.Description = strings.TrimSpace(*in.Description)
	}
	if in.CategoryID != nil {
		if *in.CategoryID == "" {
			g.CategoryID = nil
		} else if id, err := uuid.Parse(*in.CategoryID); err == nil {
			g.CategoryID = &id
		}
	}
	if in.ThumbnailURL != nil {
		g.ThumbnailURL = strings.TrimSpace(*in.ThumbnailURL)
	}
	if in.Developer != nil {
		g.Developer = strings.TrimSpace(*in.Developer)
	}
	if in.AgeRating != nil {
		g.AgeRating = strings.TrimSpace(*in.AgeRating)
	}
	if in.Orientation != nil {
		g.Orientation = strings.TrimSpace(*in.Orientation)
	}
	if in.Instructions != nil {
		g.Instructions = strings.TrimSpace(*in.Instructions)
	}
	if in.EstimatedPlayDuration != nil {
		g.EstimatedPlayDuration = strings.TrimSpace(*in.EstimatedPlayDuration)
	}
	if in.Tags != nil {
		g.Tags = normalizeTags(*in.Tags)
	}
	if in.IsFeatured != nil {
		g.IsFeatured = *in.IsFeatured
	}
	if in.SortOrder != nil {
		g.SortOrder = *in.SortOrder
	}
}

func normalizeTags(tags []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if t == "" || seen[strings.ToLower(t)] {
			continue
		}
		if len(t) > 40 {
			t = t[:40]
		}
		seen[strings.ToLower(t)] = true
		out = append(out, t)
		if len(out) == 20 {
			break
		}
	}
	return out
}

func validateGame(g *model.Game) error {
	if g.Name == "" || len(g.Name) > 120 {
		return fmt.Errorf("%w: name is required and must be at most 120 characters", ErrInvalid)
	}
	if !slugPattern.MatchString(g.Slug) {
		return fmt.Errorf("%w: slug must be lowercase letters, digits and hyphens (3-64 chars)", ErrInvalid)
	}
	switch g.Orientation {
	case "portrait", "landscape", "either":
	default:
		return fmt.Errorf("%w: orientation must be portrait, landscape or either", ErrInvalid)
	}
	if len(g.ShortDescription) > 300 {
		return fmt.Errorf("%w: shortDescription must be at most 300 characters", ErrInvalid)
	}
	if len(g.Description) > 10000 {
		return fmt.Errorf("%w: description is too long", ErrInvalid)
	}
	if len(g.Instructions) > 5000 {
		return fmt.Errorf("%w: instructions are too long", ErrInvalid)
	}
	if g.ThumbnailURL != "" && !strings.HasPrefix(g.ThumbnailURL, "https://") && !strings.HasPrefix(g.ThumbnailURL, "http://") && !strings.HasPrefix(g.ThumbnailURL, "/") {
		return fmt.Errorf("%w: thumbnailUrl must be an absolute URL or a site-relative path", ErrInvalid)
	}
	return nil
}

func (s *Service) Get(ctx context.Context, id uuid.UUID) (*model.Game, error) {
	return s.repo.ByID(ctx, id)
}

// GetPublic returns a game only if it is published.
func (s *Service) GetPublic(ctx context.Context, slug string) (*model.Game, error) {
	g, err := s.repo.BySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	if g.Status != model.GamePublished {
		return nil, ErrNotFound
	}
	return g, nil
}

func (s *Service) GetPublicDetail(ctx context.Context, slug string) (*model.Game, *model.GameVersion, error) {
	g, err := s.GetPublic(ctx, slug)
	if err != nil {
		return nil, nil, err
	}
	if g.ActiveVersionID == nil {
		return nil, nil, ErrNotFound
	}
	v, err := s.versions.ByID(ctx, *g.ActiveVersionID)
	if err != nil {
		return nil, nil, err
	}
	return g, v, nil
}

func (s *Service) List(ctx context.Context, f ListFilter) ([]model.Game, int, error) {
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 24
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	return s.repo.List(ctx, f)
}

func (s *Service) Categories(ctx context.Context) ([]model.Category, error) {
	return s.repo.Categories(ctx)
}

// SubmitReview moves a configured game into the review queue.
func (s *Service) SubmitReview(ctx context.Context, actor *model.User, id uuid.UUID, ip string) (*model.Game, error) {
	g, err := s.repo.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := model.ValidateGameTransition(g.Status, model.GameReview); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConflict, err)
	}
	if _, err := s.versions.LatestReady(ctx, g.ID); err != nil {
		return nil, fmt.Errorf("%w: a validated game version is required before review", ErrConflict)
	}
	if err := s.repo.Transition(ctx, g.ID, g.Status, model.GameReview, nil, false); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConflict, err)
	}
	s.audit.Record(ctx, actor, "game.submitted_review", "game", g.ID.String(), g, nil, ip)
	return s.repo.ByID(ctx, id)
}

// Publish makes a reviewed game publicly playable.
func (s *Service) Publish(ctx context.Context, actor *model.User, id uuid.UUID, ip string) (*model.Game, error) {
	g, err := s.repo.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := model.ValidateGameTransition(g.Status, model.GamePublished); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConflict, err)
	}
	var versionID uuid.UUID
	if v, err := s.versions.LatestReady(ctx, g.ID); err == nil {
		versionID = v.ID
	} else if g.ActiveVersionID != nil {
		versionID = *g.ActiveVersionID
	} else {
		return nil, fmt.Errorf("%w: a ready version is required before publishing", ErrConflict)
	}
	v, err := s.versions.ByID(ctx, versionID)
	if err != nil || v.Status != model.VersionReady {
		return nil, fmt.Errorf("%w: the active version is not ready", ErrConflict)
	}
	if err := s.repo.Transition(ctx, g.ID, g.Status, model.GamePublished, &versionID, true); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConflict, err)
	}
	published, err := s.repo.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	s.audit.Record(ctx, actor, "game.published", "game", g.ID.String(), g, published, ip)
	return published, nil
}

func (s *Service) Unpublish(ctx context.Context, actor *model.User, id uuid.UUID, ip string) (*model.Game, error) {
	return s.transitionAndAudit(ctx, actor, id, model.GameUnpublished, "game.unpublished", ip)
}

func (s *Service) Archive(ctx context.Context, actor *model.User, id uuid.UUID, ip string) (*model.Game, error) {
	return s.transitionAndAudit(ctx, actor, id, model.GameArchived, "game.archived", ip)
}

func (s *Service) transitionAndAudit(ctx context.Context, actor *model.User, id uuid.UUID, to, action, ip string) (*model.Game, error) {
	g, err := s.repo.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := model.ValidateGameTransition(g.Status, to); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConflict, err)
	}
	if err := s.repo.Transition(ctx, g.ID, g.Status, to, nil, false); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConflict, err)
	}
	after, err := s.repo.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	s.audit.Record(ctx, actor, action, "game", g.ID.String(), g, after, ip)
	return after, nil
}
