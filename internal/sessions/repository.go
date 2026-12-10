package sessions

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/example/game-platform/internal/model"
)

var ErrNotFound = errors.New("game session not found")

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const sessionColumns = `
	id, user_id, game_id, game_version_id, points_policy_id, status,
	started_at, ended_at, expires_at, last_event_sequence, event_count,
	max_events, metadata_json, created_at, updated_at`

func scanSession(row pgx.Row) (*model.GameSession, error) {
	var s model.GameSession
	var metadata []byte
	if err := row.Scan(&s.ID, &s.UserID, &s.GameID, &s.GameVersionID, &s.PointsPolicyID,
		&s.Status, &s.StartedAt, &s.EndedAt, &s.ExpiresAt, &s.LastEventSequence,
		&s.EventCount, &s.MaxEvents, &metadata, &s.CreatedAt, &s.UpdatedAt); err != nil {
		return nil, err
	}
	if len(metadata) > 0 {
		_ = jsonUnmarshal(metadata, &s.Metadata)
	}
	if s.Metadata == nil {
		s.Metadata = map[string]interface{}{}
	}
	return &s, nil
}

func (r *Repository) Create(ctx context.Context, s *model.GameSession) error {
	metadata, err := jsonMarshal(s.Metadata)
	if err != nil {
		return fmt.Errorf("encode session metadata: %w", err)
	}
	err = r.pool.QueryRow(ctx, `
		INSERT INTO game_sessions (id, user_id, game_id, game_version_id, points_policy_id,
			launch_token_hash, status, expires_at, max_events, metadata_json)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		RETURNING started_at, created_at, updated_at`,
		s.ID, s.UserID, s.GameID, s.GameVersionID, s.PointsPolicyID, s.LaunchTokenHash,
		s.Status, s.ExpiresAt, s.MaxEvents, metadata,
	).Scan(&s.StartedAt, &s.CreatedAt, &s.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create game session: %w", err)
	}
	s.ExpiresAt = s.ExpiresAt.UTC()
	return nil
}

func (r *Repository) ByID(ctx context.Context, id uuid.UUID) (*model.GameSession, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+sessionColumns+` FROM game_sessions WHERE id=$1`, id)
	s, err := scanSession(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("load game session: %w", err)
	}
	return s, nil
}

// TokenHash returns the stored launch-token hash for a session.
func (r *Repository) TokenHash(ctx context.Context, id uuid.UUID) (string, error) {
	var hash string
	err := r.pool.QueryRow(ctx, `SELECT launch_token_hash FROM game_sessions WHERE id=$1`, id).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return hash, err
}

// Finish transitions an active session to a terminal state.
func (r *Repository) Finish(ctx context.Context, id uuid.UUID, status string) (bool, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE game_sessions SET status=$2, ended_at=now(), updated_at=now()
		WHERE id=$1 AND status='ACTIVE'`, id, status)
	if err != nil {
		return false, fmt.Errorf("finish session: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// Touch records an accepted event sequence and increments the event counter.
func (r *Repository) Touch(ctx context.Context, id uuid.UUID, sequence, eventCount int) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE game_sessions SET last_event_sequence=$2, event_count=$3, updated_at=now()
		WHERE id=$1`, id, sequence, eventCount)
	if err != nil {
		return fmt.Errorf("update session cursor: %w", err)
	}
	return nil
}

// ExpireStale closes sessions past their expiry.
func (r *Repository) ExpireStale(ctx context.Context, limit int) (int, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE game_sessions SET status='EXPIRED', ended_at=now(), updated_at=now()
		WHERE id IN (
			SELECT id FROM game_sessions
			WHERE status='ACTIVE' AND expires_at < now()
			LIMIT $1
		)`, limit)
	if err != nil {
		return 0, fmt.Errorf("expire stale sessions: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

type HistoryItem struct {
	ID              uuid.UUID  `json:"id"`
	GameID          uuid.UUID  `json:"gameId"`
	GameName        string     `json:"gameName"`
	GameSlug        string     `json:"gameSlug"`
	ThumbnailURL    string     `json:"thumbnailUrl"`
	Status          string     `json:"status"`
	StartedAt       time.Time  `json:"startedAt"`
	EndedAt         *time.Time `json:"endedAt"`
	EventCount      int        `json:"eventCount"`
	AwardsProcessed int        `json:"awardsProcessed"`
}

func (r *Repository) History(ctx context.Context, userID uuid.UUID, limit, offset int) ([]HistoryItem, int, error) {
	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM game_sessions WHERE user_id=$1`, userID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT s.id, s.game_id, g.name, g.slug, g.thumbnail_url, s.status, s.started_at, s.ended_at,
		       (SELECT count(*) FROM game_events e WHERE e.session_id=s.id),
		       (SELECT count(*) FROM points_award_outbox o WHERE o.session_id=s.id AND o.status='PROCESSED')
		FROM game_sessions s JOIN games g ON g.id=s.game_id
		WHERE s.user_id=$1 ORDER BY s.started_at DESC LIMIT $2 OFFSET $3`,
		userID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []HistoryItem{}
	for rows.Next() {
		var h HistoryItem
		if err := rows.Scan(&h.ID, &h.GameID, &h.GameName, &h.GameSlug, &h.ThumbnailURL,
			&h.Status, &h.StartedAt, &h.EndedAt, &h.EventCount, &h.AwardsProcessed); err != nil {
			return nil, 0, err
		}
		items = append(items, h)
	}
	return items, total, rows.Err()
}

type AdminFilter struct {
	UserID *uuid.UUID
	GameID *uuid.UUID
	Status string
	Limit  int
	Offset int
}

func (r *Repository) AdminList(ctx context.Context, f AdminFilter) ([]model.GameSession, int, error) {
	where := []string{"1=1"}
	args := []interface{}{}
	if f.UserID != nil {
		args = append(args, *f.UserID)
		where = append(where, fmt.Sprintf("user_id=$%d", len(args)))
	}
	if f.GameID != nil {
		args = append(args, *f.GameID)
		where = append(where, fmt.Sprintf("game_id=$%d", len(args)))
	}
	if f.Status != "" {
		args = append(args, f.Status)
		where = append(where, fmt.Sprintf("status=$%d", len(args)))
	}
	whereSQL := " WHERE " + joinAnd(where)
	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM game_sessions`+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, f.Limit, f.Offset)
	rows, err := r.pool.Query(ctx, `SELECT `+sessionColumns+` FROM game_sessions`+whereSQL+
		fmt.Sprintf(` ORDER BY started_at DESC LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []model.GameSession{}
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *s)
	}
	return out, total, rows.Err()
}
