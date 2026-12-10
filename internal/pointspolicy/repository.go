package pointspolicy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/example/game-platform/internal/model"
)

var ErrNotFound = errors.New("points policy not found")

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const policyColumns = `
	id, game_id, game_version_id, version, enabled, configuration_json, status,
	created_by, approved_by, effective_at, created_at`

func scanPolicy(row pgx.Row) (*model.PointsPolicy, error) {
	var p model.PointsPolicy
	var config []byte
	if err := row.Scan(&p.ID, &p.GameID, &p.GameVersionID, &p.Version, &p.Enabled,
		&config, &p.Status, &p.CreatedBy, &p.ApprovedBy, &p.EffectiveAt, &p.CreatedAt); err != nil {
		return nil, err
	}
	if len(config) > 0 {
		_ = json.Unmarshal(config, &p.Configuration)
	}
	return &p, nil
}

func (r *Repository) ActiveForGame(ctx context.Context, gameID uuid.UUID) (*model.PointsPolicy, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+policyColumns+` FROM game_points_policies
		WHERE game_id=$1 AND status='ACTIVE' ORDER BY version DESC LIMIT 1`, gameID)
	p, err := scanPolicy(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("load active points policy: %w", err)
	}
	return p, nil
}

func (r *Repository) ByID(ctx context.Context, id uuid.UUID) (*model.PointsPolicy, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+policyColumns+` FROM game_points_policies WHERE id=$1`, id)
	p, err := scanPolicy(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("load points policy: %w", err)
	}
	return p, nil
}

// CreateVersion atomically appends a new ACTIVE policy version and supersedes
// the previous one. Existing sessions keep the policy ID they started with.
func (r *Repository) CreateVersion(ctx context.Context, p *model.PointsPolicy) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin policy transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Serialize policy versioning per game.
	if _, err := tx.Exec(ctx, `SELECT id FROM games WHERE id=$1 FOR UPDATE`, p.GameID); err != nil {
		return fmt.Errorf("lock game: %w", err)
	}
	if err := tx.QueryRow(ctx, `SELECT COALESCE(max(version),0)+1 FROM game_points_policies WHERE game_id=$1`, p.GameID).Scan(&p.Version); err != nil {
		return fmt.Errorf("next policy version: %w", err)
	}
	// The stored policy version is authoritative.
	p.Configuration.PolicyVersion = p.Version
	if _, err := tx.Exec(ctx, `UPDATE game_points_policies SET status='SUPERSEDED'
		WHERE game_id=$1 AND status='ACTIVE'`, p.GameID); err != nil {
		return fmt.Errorf("supersede previous policy: %w", err)
	}
	config, err := json.Marshal(p.Configuration)
	if err != nil {
		return fmt.Errorf("encode policy: %w", err)
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO game_points_policies (game_id, game_version_id, version, enabled,
			configuration_json, status, created_by, approved_by, effective_at)
		VALUES ($1,$2,$3,$4,$5,'ACTIVE',$6,$6,now())
		RETURNING id, status, effective_at, created_at`,
		p.GameID, p.GameVersionID, p.Version, p.Enabled, config, p.CreatedBy,
	).Scan(&p.ID, &p.Status, &p.EffectiveAt, &p.CreatedAt)
	if err != nil {
		return fmt.Errorf("create points policy: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit points policy: %w", err)
	}
	return nil
}

func (r *Repository) History(ctx context.Context, gameID uuid.UUID) ([]model.PointsPolicy, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+policyColumns+` FROM game_points_policies
		WHERE game_id=$1 ORDER BY version DESC`, gameID)
	if err != nil {
		return nil, fmt.Errorf("list points policies: %w", err)
	}
	defer rows.Close()
	out := []model.PointsPolicy{}
	for rows.Next() {
		p, err := scanPolicy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}
