package awards

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/example/game-platform/internal/model"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const awardColumns = `
	id, game_event_id, session_id, user_id, game_id, event_type, points_action,
	idempotency_key, status, attempt_count, next_attempt_at, COALESCE(last_error,''),
	COALESCE(points_engine_reference,''), processed_at, created_at, updated_at`

func scanAward(row interface{ Scan(...interface{}) error }) (*model.Award, error) {
	var a model.Award
	if err := row.Scan(&a.ID, &a.GameEventID, &a.SessionID, &a.UserID, &a.GameID,
		&a.EventType, &a.PointsAction, &a.IdempotencyKey, &a.Status, &a.AttemptCount,
		&a.NextAttemptAt, &a.LastError, &a.PointsEngineReference, &a.ProcessedAt,
		&a.CreatedAt, &a.UpdatedAt); err != nil {
		return nil, err
	}
	return &a, nil
}

// ClaimDue atomically leases up to limit pending awards for processing.
func (r *Repository) ClaimDue(ctx context.Context, limit int) ([]model.Award, error) {
	rows, err := r.pool.Query(ctx, `
		UPDATE points_award_outbox o SET status='PROCESSING', attempt_count=o.attempt_count+1, updated_at=now()
		WHERE o.id IN (
			SELECT id FROM points_award_outbox
			WHERE status='PENDING' AND next_attempt_at <= now()
			ORDER BY next_attempt_at ASC
			LIMIT $1
			FOR UPDATE SKIP LOCKED
		)
		RETURNING `+awardColumns, limit)
	if err != nil {
		return nil, fmt.Errorf("claim awards: %w", err)
	}
	defer rows.Close()
	out := []model.Award{}
	for rows.Next() {
		a, err := scanAward(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

func (r *Repository) MarkProcessed(ctx context.Context, id uuid.UUID, reference string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE points_award_outbox SET status='PROCESSED', points_engine_reference=$2,
			processed_at=now(), last_error=NULL, updated_at=now()
		WHERE id=$1`, id, reference)
	if err != nil {
		return fmt.Errorf("mark award processed: %w", err)
	}
	return nil
}

// MarkRetry schedules another attempt, or parks the award as DEAD once the
// attempt budget is exhausted.
func (r *Repository) MarkRetry(ctx context.Context, id uuid.UUID, reason string, next time.Time, dead bool) error {
	status := model.OutboxPending
	if dead {
		status = model.OutboxDead
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE points_award_outbox SET status=$2, last_error=$3, next_attempt_at=$4, updated_at=now()
		WHERE id=$1`, id, status, reason, next)
	if err != nil {
		return fmt.Errorf("reschedule award: %w", err)
	}
	return nil
}

func (r *Repository) MarkDead(ctx context.Context, id uuid.UUID, reason string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE points_award_outbox SET status='DEAD', last_error=$2, updated_at=now()
		WHERE id=$1`, id, reason)
	if err != nil {
		return fmt.Errorf("mark award dead: %w", err)
	}
	return nil
}

func (r *Repository) ListBySession(ctx context.Context, sessionID uuid.UUID) ([]model.Award, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+awardColumns+`
		FROM points_award_outbox WHERE session_id=$1 ORDER BY created_at`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("list session awards: %w", err)
	}
	defer rows.Close()
	out := []model.Award{}
	for rows.Next() {
		a, err := scanAward(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

type AdminFilter struct {
	Status    string
	GameID    *uuid.UUID
	SessionID *uuid.UUID
	Limit     int
	Offset    int
}

func (r *Repository) AdminList(ctx context.Context, f AdminFilter) ([]model.Award, int, error) {
	where := "1=1"
	args := []interface{}{}
	if f.Status != "" {
		args = append(args, f.Status)
		where += fmt.Sprintf(" AND status=$%d", len(args))
	}
	if f.GameID != nil {
		args = append(args, *f.GameID)
		where += fmt.Sprintf(" AND game_id=$%d", len(args))
	}
	if f.SessionID != nil {
		args = append(args, *f.SessionID)
		where += fmt.Sprintf(" AND session_id=$%d", len(args))
	}
	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM points_award_outbox WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, f.Limit, f.Offset)
	rows, err := r.pool.Query(ctx, `SELECT `+awardColumns+` FROM points_award_outbox WHERE `+where+
		fmt.Sprintf(` ORDER BY created_at DESC LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []model.Award{}
	for rows.Next() {
		a, err := scanAward(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *a)
	}
	return out, total, rows.Err()
}

// CountBacklog reports outstanding awards for metrics and alerting.
func (r *Repository) CountBacklog(ctx context.Context) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT count(*) FROM points_award_outbox
		WHERE status IN ('PENDING','PROCESSING','DEAD')`).Scan(&n)
	return n, err
}
