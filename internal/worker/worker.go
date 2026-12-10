// Package worker runs the platform's background loops: the points-award
// outbox and expired-session sweeping.
package worker

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/example/game-platform/internal/awards"
	"github.com/example/game-platform/internal/sessions"
)

type Runner struct {
	Awards   *awards.Worker
	Sessions *sessions.Service
	Logger   *slog.Logger
	Interval time.Duration
}

// Run starts both loops and blocks until the context is cancelled. Both loops
// finish in-flight work before returning.
func (r *Runner) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		r.Awards.Run(ctx, r.Interval)
	}()

	go func() {
		defer wg.Done()
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if n, err := r.Sessions.ExpireStale(ctx); err != nil {
					if ctx.Err() == nil {
						r.Logger.Error("expire game sessions", "error", err)
					}
				} else if n > 0 {
					r.Logger.Info("expired game sessions", "count", n)
				}
			}
		}
	}()

	wg.Wait()
}
