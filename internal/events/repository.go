package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/example/game-platform/internal/model"
)

var (
	ErrDuplicateEvent = errors.New("event has already been accepted")
	ErrSequenceTaken  = errors.New("event sequence conflicts with an accepted event")
	ErrInactive       = errors.New("game session is not active")
	ErrEventLimit     = errors.New("game session event limit reached")
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// AwardCandidate is an outbox record plus the policy trigger rules that decide
// whether it may be created.
type AwardCandidate struct {
	Award       model.Award
	TriggerMode string
	MaxAwards   int
}

// Accept stores an event and, when eligible, its outbox record and the updated
// session cursor in one transaction. It applies trigger limits while holding a
// row lock on the session, so concurrent submissions cannot double-award.
func (r *Repository) Accept(ctx context.Context, ev *model.GameEvent, candidate *AwardCandidate) (*model.Award, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin event transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status string
	var eventCount, maxEvents, lastSequence int
	if err := tx.QueryRow(ctx, `
		SELECT status, event_count, max_events, last_event_sequence FROM game_sessions WHERE id=$1 FOR UPDATE`,
		ev.SessionID).Scan(&status, &eventCount, &maxEvents, &lastSequence); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrInactive
		}
		return nil, fmt.Errorf("lock session: %w", err)
	}
	// Idempotent retries are recognized before sequence/status checks so a
	// client can safely resend an event that was already accepted.
	var existingID uuid.UUID
	err = tx.QueryRow(ctx, `
		SELECT id FROM game_events WHERE session_id=$1 AND client_event_id=$2`,
		ev.SessionID, ev.ClientEventID).Scan(&existingID)
	if err == nil {
		return nil, ErrDuplicateEvent
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("check duplicate event: %w", err)
	}

	if status != model.SessionActive {
		return nil, ErrInactive
	}
	if eventCount >= maxEvents {
		return nil, ErrEventLimit
	}
	if ev.Sequence <= lastSequence {
		return nil, ErrSequenceTaken
	}

	payload, err := json.Marshal(ev.Payload)
	if err != nil {
		return nil, fmt.Errorf("encode event payload: %w", err)
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO game_events (session_id, client_event_id, event_type, sequence,
			payload_json, occurred_at, validation_status)
		VALUES ($1,$2,$3,$4,$5,$6,'ACCEPTED')
		ON CONFLICT (session_id, client_event_id) DO NOTHING
		RETURNING id, received_at`,
		ev.SessionID, ev.ClientEventID, ev.EventType, ev.Sequence, payload, ev.OccurredAt,
	).Scan(&ev.ID, &ev.ReceivedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrDuplicateEvent
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrSequenceTaken
		}
		return nil, fmt.Errorf("insert event: %w", err)
	}

	var created *model.Award
	if candidate != nil {
		var existing int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM points_award_outbox
			WHERE session_id=$1 AND event_type=$2`, ev.SessionID, ev.EventType).Scan(&existing); err != nil {
			return nil, fmt.Errorf("count session awards: %w", err)
		}
		eligible := true
		switch candidate.TriggerMode {
		case "once_per_session":
			eligible = existing == 0
		case "per_event":
			eligible = candidate.MaxAwards <= 0 || existing < candidate.MaxAwards
		default:
			eligible = false
		}
		if eligible {
			a := candidate.Award
			a.ID = uuid.New()
			a.GameEventID = ev.ID
			a.Status = model.OutboxPending
			err := tx.QueryRow(ctx, `
				INSERT INTO points_award_outbox (id, game_event_id, session_id, user_id,
					game_id, event_type, points_action, idempotency_key, status)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'PENDING')
				RETURNING next_attempt_at, created_at, updated_at`,
				a.ID, a.GameEventID, a.SessionID, a.UserID, a.GameID, a.EventType,
				a.PointsAction, a.IdempotencyKey,
			).Scan(&a.NextAttemptAt, &a.CreatedAt, &a.UpdatedAt)
			if err != nil {
				return nil, fmt.Errorf("queue point award: %w", err)
			}
			created = &a
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE game_sessions SET last_event_sequence=$2, event_count=event_count+1, updated_at=now()
		WHERE id=$1`, ev.SessionID, ev.Sequence); err != nil {
		return nil, fmt.Errorf("advance session cursor: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit event: %w", err)
	}
	return created, nil
}

func (r *Repository) ListBySession(ctx context.Context, sessionID uuid.UUID) ([]model.GameEvent, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, session_id, client_event_id, event_type, sequence, payload_json,
		       occurred_at, received_at, validation_status, COALESCE(rejection_reason,'')
		FROM game_events WHERE session_id=$1 ORDER BY sequence`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("list session events: %w", err)
	}
	defer rows.Close()
	out := []model.GameEvent{}
	for rows.Next() {
		var e model.GameEvent
		var payload []byte
		if err := rows.Scan(&e.ID, &e.SessionID, &e.ClientEventID, &e.EventType, &e.Sequence,
			&payload, &e.OccurredAt, &e.ReceivedAt, &e.ValidationStatus, &e.RejectionReason); err != nil {
			return nil, err
		}
		if len(payload) > 0 {
			_ = json.Unmarshal(payload, &e.Payload)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

type AdminFilter struct {
	SessionID *uuid.UUID
	EventType string
	Limit     int
	Offset    int
}

func (r *Repository) AdminList(ctx context.Context, f AdminFilter) ([]model.GameEvent, int, error) {
	where := "1=1"
	args := []interface{}{}
	if f.SessionID != nil {
		args = append(args, *f.SessionID)
		where += fmt.Sprintf(" AND session_id=$%d", len(args))
	}
	if f.EventType != "" {
		args = append(args, f.EventType)
		where += fmt.Sprintf(" AND event_type=$%d", len(args))
	}
	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM game_events WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, f.Limit, f.Offset)
	rows, err := r.pool.Query(ctx, `
		SELECT id, session_id, client_event_id, event_type, sequence, payload_json,
		       occurred_at, received_at, validation_status, COALESCE(rejection_reason,'')
		FROM game_events WHERE `+where+
		fmt.Sprintf(` ORDER BY received_at DESC LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []model.GameEvent{}
	for rows.Next() {
		var e model.GameEvent
		var payload []byte
		if err := rows.Scan(&e.ID, &e.SessionID, &e.ClientEventID, &e.EventType, &e.Sequence,
			&payload, &e.OccurredAt, &e.ReceivedAt, &e.ValidationStatus, &e.RejectionReason); err != nil {
			return nil, 0, err
		}
		if len(payload) > 0 {
			_ = json.Unmarshal(payload, &e.Payload)
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}
