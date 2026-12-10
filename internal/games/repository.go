package games

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/example/game-platform/internal/model"
)

var ErrNotFound = errors.New("game not found")

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const gameColumns = `
	g.id, g.name, g.slug, g.short_description, g.description, g.category_id,
	COALESCE(c.name, ''), g.thumbnail_url, g.developer, g.age_rating, g.orientation,
	g.instructions, g.estimated_play_duration, g.tags, g.status, g.is_featured,
	g.sort_order, g.active_version_id, COALESCE(v.version, ''), g.created_by,
	g.published_at, g.created_at, g.updated_at,
	COALESCE((SELECT p.enabled FROM game_points_policies p
	          WHERE p.game_id = g.id AND p.status = 'ACTIVE'
	          ORDER BY p.version DESC LIMIT 1), false)`

const gameFrom = `
	FROM games g
	LEFT JOIN game_categories c ON c.id = g.category_id
	LEFT JOIN game_versions v ON v.id = g.active_version_id`

func scanGame(row pgx.Row, g *model.Game) error {
	return row.Scan(&g.ID, &g.Name, &g.Slug, &g.ShortDescription, &g.Description, &g.CategoryID,
		&g.CategoryName, &g.ThumbnailURL, &g.Developer, &g.AgeRating, &g.Orientation,
		&g.Instructions, &g.EstimatedPlayDuration, &g.Tags, &g.Status, &g.IsFeatured,
		&g.SortOrder, &g.ActiveVersionID, &g.ActiveVersion, &g.CreatedBy,
		&g.PublishedAt, &g.CreatedAt, &g.UpdatedAt, &g.PointsEnabled)
}

func (r *Repository) Create(ctx context.Context, g *model.Game) error {
	err := r.pool.QueryRow(ctx, `
		INSERT INTO games (name, slug, short_description, description, category_id,
			thumbnail_url, developer, age_rating, orientation, instructions,
			estimated_play_duration, tags, status, is_featured, sort_order, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
		RETURNING id, created_at, updated_at`,
		g.Name, g.Slug, g.ShortDescription, g.Description, g.CategoryID,
		g.ThumbnailURL, g.Developer, g.AgeRating, g.Orientation, g.Instructions,
		g.EstimatedPlayDuration, g.Tags, g.Status, g.IsFeatured, g.SortOrder, g.CreatedBy,
	).Scan(&g.ID, &g.CreatedAt, &g.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create game: %w", err)
	}
	return nil
}

func (r *Repository) ByID(ctx context.Context, id uuid.UUID) (*model.Game, error) {
	var g model.Game
	row := r.pool.QueryRow(ctx, `SELECT `+gameColumns+gameFrom+` WHERE g.id = $1`, id)
	if err := scanGame(row, &g); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("load game: %w", err)
	}
	return &g, nil
}

func (r *Repository) BySlug(ctx context.Context, slug string) (*model.Game, error) {
	var g model.Game
	row := r.pool.QueryRow(ctx, `SELECT `+gameColumns+gameFrom+` WHERE g.slug = $1`, slug)
	if err := scanGame(row, &g); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("load game by slug: %w", err)
	}
	return &g, nil
}

func (r *Repository) Update(ctx context.Context, g *model.Game) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE games SET name=$2, slug=$3, short_description=$4, description=$5,
			category_id=$6, thumbnail_url=$7, developer=$8, age_rating=$9,
			orientation=$10, instructions=$11, estimated_play_duration=$12,
			tags=$13, is_featured=$14, sort_order=$15, updated_at=now()
		WHERE id=$1`,
		g.ID, g.Name, g.Slug, g.ShortDescription, g.Description, g.CategoryID,
		g.ThumbnailURL, g.Developer, g.AgeRating, g.Orientation, g.Instructions,
		g.EstimatedPlayDuration, g.Tags, g.IsFeatured, g.SortOrder,
	)
	if err != nil {
		return fmt.Errorf("update game: %w", err)
	}
	return nil
}

// Transition moves a game to a new lifecycle state, optionally activating a
// version. It is conditional on the current status to avoid races.
func (r *Repository) Transition(ctx context.Context, id uuid.UUID, from, to string, activeVersionID *uuid.UUID, published bool) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE games SET status=$3, updated_at=now(),
			active_version_id=COALESCE($4, active_version_id),
			published_at=CASE WHEN $5 THEN now() ELSE published_at END
		WHERE id=$1 AND status=$2`, id, from, to, activeVersionID, published)
	if err != nil {
		return fmt.Errorf("transition game: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("game is no longer in status %s", from)
	}
	return nil
}

// SetStatus force-sets the status used by the upload pipeline.
func (r *Repository) SetStatus(ctx context.Context, id uuid.UUID, to string) error {
	_, err := r.pool.Exec(ctx, `UPDATE games SET status=$2, updated_at=now() WHERE id=$1`, id, to)
	if err != nil {
		return fmt.Errorf("set game status: %w", err)
	}
	return nil
}

type ListFilter struct {
	Search    string
	Status    string
	Category  string
	Featured  *bool
	Published bool
	Limit     int
	Offset    int
}

func (r *Repository) List(ctx context.Context, f ListFilter) ([]model.Game, int, error) {
	where := []string{"1=1"}
	args := []interface{}{}
	add := func(cond string, val interface{}) {
		args = append(args, val)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if f.Published {
		where = append(where, "g.status = 'PUBLISHED'")
	}
	if f.Status != "" {
		add("g.status = $%d", f.Status)
	}
	if f.Category != "" {
		add("c.slug = $%d", f.Category)
	}
	if f.Featured != nil {
		add("g.is_featured = $%d", *f.Featured)
	}
	if f.Search != "" {
		args = append(args, "%"+strings.ToLower(f.Search)+"%")
		where = append(where, fmt.Sprintf("(lower(g.name) LIKE $%d OR lower(g.description) LIKE $%d)", len(args), len(args)))
	}
	whereSQL := strings.Join(where, " AND ")

	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) `+gameFrom+` WHERE `+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count games: %w", err)
	}
	args = append(args, f.Limit, f.Offset)
	rows, err := r.pool.Query(ctx, `SELECT `+gameColumns+gameFrom+` WHERE `+whereSQL+
		fmt.Sprintf(` ORDER BY g.is_featured DESC, g.sort_order ASC, g.name ASC LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list games: %w", err)
	}
	defer rows.Close()

	out := []model.Game{}
	for rows.Next() {
		var g model.Game
		if err := scanGame(rows, &g); err != nil {
			return nil, 0, err
		}
		out = append(out, g)
	}
	return out, total, rows.Err()
}

func (r *Repository) Categories(ctx context.Context) ([]model.Category, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, name, slug, sort_order, status FROM game_categories
		WHERE status = 'ACTIVE' ORDER BY sort_order, name`)
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	defer rows.Close()
	out := []model.Category{}
	for rows.Next() {
		var c model.Category
		if err := rows.Scan(&c.ID, &c.Name, &c.Slug, &c.SortOrder, &c.Status); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *Repository) CategoryByID(ctx context.Context, id uuid.UUID) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM game_categories WHERE id=$1)`, id).Scan(&exists)
	return exists, err
}
