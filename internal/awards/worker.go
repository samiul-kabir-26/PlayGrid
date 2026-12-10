package awards

import (
	"context"
	"errors"
	"log/slog"
	"math/rand"
	"time"

	"github.com/example/game-platform/internal/model"
	"github.com/example/game-platform/internal/pointsengine"
)

// Worker drains the transactional outbox, calling the Points Engine with
// idempotency keys and retrying only transient failures.
type Worker struct {
	repo        *Repository
	engine      pointsengine.Client
	logger      *slog.Logger
	maxAttempts int
	batchSize   int
}

func NewWorker(repo *Repository, engine pointsengine.Client, logger *slog.Logger, maxAttempts int) *Worker {
	return &Worker{repo: repo, engine: engine, logger: logger, maxAttempts: maxAttempts, batchSize: 20}
}

// Run polls until the context is cancelled.
func (w *Worker) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if n, err := w.ProcessOnce(ctx); err != nil {
				if ctx.Err() == nil {
					w.logger.Error("award worker pass failed", "error", err)
				}
			} else if n > 0 {
				w.logger.Info("award worker processed batch", "count", n)
			}
		}
	}
}

// ProcessOnce claims and handles one batch, returning how many were handled.
func (w *Worker) ProcessOnce(ctx context.Context) (int, error) {
	batch, err := w.repo.ClaimDue(ctx, w.batchSize)
	if err != nil {
		return 0, err
	}
	for i := range batch {
		if err := w.process(ctx, &batch[i]); err != nil && ctx.Err() == nil {
			w.logger.Error("process award", "award_id", batch[i].ID, "error", err)
		}
	}
	return len(batch), nil
}

func (w *Worker) process(ctx context.Context, a *model.Award) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	result, err := w.engine.Award(ctx, pointsengine.AwardRequest{
		IdempotencyKey: a.IdempotencyKey,
		UserID:         a.UserID,
		Action:         a.PointsAction,
		GameID:         a.GameID,
		SessionID:      a.SessionID,
		EventID:        a.GameEventID,
		EventType:      a.EventType,
		OccurredAt:     a.CreatedAt,
	})
	if err == nil {
		reference := ""
		if result != nil {
			reference = result.Reference
		}
		return w.repo.MarkProcessed(ctx, a.ID, reference)
	}

	if errors.Is(err, pointsengine.ErrPermanent) {
		w.logger.Warn("points engine permanently rejected award", "award_id", a.ID, "error", err)
		return w.repo.MarkDead(ctx, a.ID, err.Error())
	}

	dead := a.AttemptCount >= w.maxAttempts
	next := time.Now().Add(backoff(a.AttemptCount))
	if dead {
		next = time.Now()
	}
	w.logger.Warn("award attempt failed; scheduling retry",
		"award_id", a.ID, "attempt", a.AttemptCount, "dead", dead, "error", err)
	return w.repo.MarkRetry(ctx, a.ID, err.Error(), next, dead)
}

// backoff returns exponential delay with jitter, capped at one hour.
func backoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	d := 15 * time.Second * time.Duration(1<<uint(min(attempt-1, 8)))
	if d > time.Hour {
		d = time.Hour
	}
	jitter := time.Duration(rand.Int63n(int64(d / 4)))
	return d + jitter
}
