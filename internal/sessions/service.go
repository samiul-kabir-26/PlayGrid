package sessions

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/example/game-platform/internal/auth"
	"github.com/example/game-platform/internal/model"
	"github.com/example/game-platform/internal/pointspolicy"
)

var (
	ErrGameUnavailable = errors.New("game is not available to play")
	ErrInactive        = errors.New("game session is no longer active")
	ErrInvalidLaunch   = errors.New("invalid or expired launch token")
	ErrForbidden       = errors.New("game session does not belong to this user")
)

type GameReader interface {
	BySlug(ctx context.Context, slug string) (*model.Game, error)
	ByID(ctx context.Context, id uuid.UUID) (*model.Game, error)
}

type VersionReader interface {
	ByID(ctx context.Context, id uuid.UUID) (*model.GameVersion, error)
	LatestReady(ctx context.Context, gameID uuid.UUID) (*model.GameVersion, error)
}

type Service struct {
	repo       *Repository
	games      GameReader
	versions   VersionReader
	policies   *pointspolicy.Repository
	tokens     *auth.TokenManager
	sessionTTL time.Duration
	launchTTL  time.Duration
	maxEvents  int
	assetBase  string
}

func NewService(repo *Repository, games GameReader, versions VersionReader, policies *pointspolicy.Repository,
	tokens *auth.TokenManager, sessionTTL, launchTTL time.Duration, maxEvents int, assetBase string) *Service {
	return &Service{
		repo: repo, games: games, versions: versions, policies: policies, tokens: tokens,
		sessionTTL: sessionTTL, launchTTL: launchTTL, maxEvents: maxEvents, assetBase: assetBase,
	}
}

type CreateInput struct {
	GameSlug string                 `json:"gameSlug"`
	Metadata map[string]interface{} `json:"metadata,omitempty"`
}

type Created struct {
	Session       *model.GameSession `json:"session"`
	LaunchToken   string             `json:"launchToken"`
	GameURL       string             `json:"gameUrl"`
	Game          *model.Game        `json:"game"`
	Version       *model.GameVersion `json:"version"`
	PointsEnabled bool               `json:"pointsEnabled"`
	SDKVersion    string             `json:"sdkVersion"`
}

// Context is the server-validated launch context for a game iframe.
type Context struct {
	Session      *model.GameSession
	Game         *model.Game
	Version      *model.GameVersion
	PointsPolicy *model.PointsPolicy
}

func (s *Service) Create(ctx context.Context, user *model.User, in CreateInput) (*Created, error) {
	slug := strings.TrimSpace(strings.ToLower(in.GameSlug))
	if slug == "" {
		return nil, fmt.Errorf("%w: gameSlug is required", ErrGameUnavailable)
	}
	game, err := s.games.BySlug(ctx, slug)
	if err != nil {
		return nil, ErrGameUnavailable
	}
	if game.Status != model.GamePublished || game.ActiveVersionID == nil {
		return nil, ErrGameUnavailable
	}
	version, err := s.versions.ByID(ctx, *game.ActiveVersionID)
	if err != nil || version.Status != model.VersionReady {
		return nil, ErrGameUnavailable
	}
	return s.newSession(ctx, user, game, version, sanitizeMetadata(in.Metadata), false)
}

// CreatePreview lets an admin launch any READY version, including one that is
// not yet published, so configuration can be tested.
func (s *Service) CreatePreview(ctx context.Context, admin *model.User, game *model.Game) (*Created, error) {
	if game.ActiveVersionID != nil {
		if v, err := s.versions.ByID(ctx, *game.ActiveVersionID); err == nil && v.Status == model.VersionReady {
			return s.newSession(ctx, admin, game, v, map[string]interface{}{"preview": true}, true)
		}
	}
	// Fall back to the newest ready version so previews work before publish.
	newest, err := s.versions.LatestReady(ctx, game.ID)
	if err != nil {
		return nil, ErrGameUnavailable
	}
	return s.newSession(ctx, admin, game, newest, map[string]interface{}{"preview": true}, true)
}

func (s *Service) newSession(ctx context.Context, user *model.User, game *model.Game, version *model.GameVersion,
	metadata map[string]interface{}, preview bool) (*Created, error) {
	sessionID := uuid.New()
	token, err := s.tokens.IssueLaunchToken(user.ID, sessionID, s.launchTTL)
	if err != nil {
		return nil, fmt.Errorf("issue launch token: %w", err)
	}
	policy, err := s.policies.ActiveForGame(ctx, game.ID)
	if err != nil && !errors.Is(err, pointspolicy.ErrNotFound) {
		return nil, err
	}
	var policyID *uuid.UUID
	enabled := false
	if policy != nil {
		policyID = &policy.ID
		enabled = policy.Enabled
	}

	sess := &model.GameSession{
		ID:              sessionID,
		UserID:          user.ID,
		GameID:          game.ID,
		GameVersionID:   version.ID,
		PointsPolicyID:  policyID,
		LaunchTokenHash: hashToken(token),
		Status:          model.SessionActive,
		ExpiresAt:       time.Now().Add(s.sessionTTL),
		MaxEvents:       s.maxEvents,
		Metadata:        metadata,
	}
	if err := s.repo.Create(ctx, sess); err != nil {
		return nil, err
	}
	return &Created{
		Session:       sess,
		LaunchToken:   token,
		GameURL:       s.assetURL(game.ID, version.ID, version.EntryPath),
		Game:          game,
		Version:       version,
		PointsEnabled: enabled,
		SDKVersion:    version.SDKVersion,
	}, nil
}

// ValidateLaunch authenticates a launch token and returns the trusted context.
func (s *Service) ValidateLaunch(ctx context.Context, sessionID uuid.UUID, token string) (*Context, error) {
	claims, err := s.tokens.Verify(token)
	if err != nil || claims.Type != "launch" || claims.SessionID != sessionID {
		return nil, ErrInvalidLaunch
	}
	sess, err := s.repo.ByID(ctx, sessionID)
	if err != nil {
		return nil, ErrInvalidLaunch
	}
	storedHash, err := s.repo.TokenHash(ctx, sessionID)
	if err != nil {
		return nil, ErrInvalidLaunch
	}
	if subtle.ConstantTimeCompare([]byte(storedHash), []byte(hashToken(token))) != 1 {
		return nil, ErrInvalidLaunch
	}
	if claims.Subject != sess.UserID {
		return nil, ErrInvalidLaunch
	}
	if sess.Status != model.SessionActive {
		return nil, ErrInactive
	}
	if time.Now().After(sess.ExpiresAt) {
		_, _ = s.repo.Finish(ctx, sess.ID, model.SessionExpired)
		return nil, ErrInactive
	}
	game, err := s.games.ByID(ctx, sess.GameID)
	if err != nil {
		return nil, ErrInvalidLaunch
	}
	version, err := s.versions.ByID(ctx, sess.GameVersionID)
	if err != nil {
		return nil, ErrInvalidLaunch
	}
	var policy *model.PointsPolicy
	if sess.PointsPolicyID != nil {
		policy, _ = s.policies.ByID(ctx, *sess.PointsPolicyID)
	}
	return &Context{Session: sess, Game: game, Version: version, PointsPolicy: policy}, nil
}

func (s *Service) Get(ctx context.Context, user *model.User, id uuid.UUID) (*model.GameSession, error) {
	sess, err := s.repo.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if sess.UserID != user.ID && !isAdmin(user.Role) {
		return nil, ErrForbidden
	}
	return sess, nil
}

func (s *Service) Complete(ctx context.Context, user *model.User, id uuid.UUID) (*model.GameSession, error) {
	sess, err := s.Get(ctx, user, id)
	if err != nil {
		return nil, err
	}
	if sess.Status == model.SessionActive {
		if _, err := s.repo.Finish(ctx, id, model.SessionCompleted); err != nil {
			return nil, err
		}
	}
	return s.repo.ByID(ctx, id)
}

func (s *Service) History(ctx context.Context, user *model.User, limit, offset int) ([]HistoryItem, int, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	return s.repo.History(ctx, user.ID, limit, offset)
}

func (s *Service) AdminList(ctx context.Context, f AdminFilter) ([]model.GameSession, int, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	return s.repo.AdminList(ctx, f)
}

func (s *Service) ExpireStale(ctx context.Context) (int, error) {
	return s.repo.ExpireStale(ctx, 200)
}

func (s *Service) assetURL(gameID, versionID uuid.UUID, entry string) string {
	base := s.assetBase
	if base == "" {
		base = "/game-assets"
	}
	return strings.TrimRight(base, "/") + "/" + gameID.String() + "/" + versionID.String() + "/" + entry
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func sanitizeMetadata(in map[string]interface{}) map[string]interface{} {
	out := map[string]interface{}{}
	for k, v := range in {
		if len(out) >= 20 {
			break
		}
		if len(k) > 64 {
			continue
		}
		switch v.(type) {
		case string, float64, bool, nil:
			out[k] = v
		}
	}
	return out
}

func isAdmin(role string) bool {
	return role == model.RoleSuperAdmin || role == model.RoleGameAdmin || role == model.RoleGameReview || role == model.RoleAnalyst
}
