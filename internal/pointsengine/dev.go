package pointsengine

import (
	"context"
	"log/slog"
)

// DevClient is used only when POINTS_ENGINE_URL is empty. It marks awards as
// processed locally so the platform can be run end-to-end without a Points
// Engine; it never invents point balances.
type DevClient struct {
	logger *slog.Logger
}

func NewDevClient(logger *slog.Logger) *DevClient { return &DevClient{logger: logger} }

func (c *DevClient) Award(ctx context.Context, req AwardRequest) (*AwardResult, error) {
	c.logger.Warn("POINTS_ENGINE_URL is not configured; award recorded with the development client",
		"action", req.Action, "idempotency_key", req.IdempotencyKey)
	return &AwardResult{Accepted: true, Reference: "dev-" + req.IdempotencyKey}, nil
}
