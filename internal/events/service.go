package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/example/game-platform/internal/model"
	"github.com/example/game-platform/internal/sessions"
)

var (
	ErrInvalidEvent = errors.New("invalid gameplay event")
	ErrRejected     = errors.New("gameplay event rejected by plausibility checks")
)

type Service struct {
	repo     *Repository
	sessions *sessions.Service
	logger   *slog.Logger
}

func NewService(repo *Repository, sessionSvc *sessions.Service, logger *slog.Logger) *Service {
	return &Service{repo: repo, sessions: sessionSvc, logger: logger}
}

type EventInput struct {
	EventID    string                 `json:"eventId"`
	EventType  string                 `json:"eventType"`
	OccurredAt string                 `json:"occurredAt"`
	Sequence   int                    `json:"sequence"`
	Payload    map[string]interface{} `json:"payload"`
}

type Result struct {
	Event     *model.GameEvent `json:"event,omitempty"`
	Award     *model.Award     `json:"award,omitempty"`
	Duplicate bool             `json:"duplicate"`
}

func (s *Service) Ingest(ctx context.Context, sessionID uuid.UUID, launchToken string, in EventInput) (*Result, error) {
	sctx, err := s.sessions.ValidateLaunch(ctx, sessionID, launchToken)
	if err != nil {
		return nil, err
	}

	if _, err := uuid.Parse(in.EventID); err != nil {
		return nil, fmt.Errorf("%w: eventId must be a UUID", ErrInvalidEvent)
	}
	eventType := strings.TrimSpace(in.EventType)
	if eventType == "" || len(eventType) > 64 {
		return nil, fmt.Errorf("%w: eventType is required", ErrInvalidEvent)
	}
	if in.Sequence <= 0 {
		return nil, fmt.Errorf("%w: sequence must be a positive integer", ErrInvalidEvent)
	}
	var mapping *model.EventMapping
	var policy *model.PointsPolicy
	if sctx.PointsPolicy != nil {
		policy = sctx.PointsPolicy
		mapping = policy.Configuration.MappingFor(eventType)
	}
	if !model.IsStandardEventType(eventType) && mapping == nil {
		return nil, fmt.Errorf("%w: event type %q is not enabled for this game", ErrInvalidEvent, eventType)
	}

	now := time.Now().UTC()
	occurredAt := now
	if in.OccurredAt != "" {
		t, err := time.Parse(time.RFC3339, in.OccurredAt)
		if err != nil {
			return nil, fmt.Errorf("%w: occurredAt must be RFC3339", ErrInvalidEvent)
		}
		occurredAt = t.UTC()
	}
	if occurredAt.After(now.Add(5 * time.Minute)) {
		return nil, fmt.Errorf("%w: occurredAt is in the future", ErrRejected)
	}
	if occurredAt.Before(sctx.Session.StartedAt.Add(-time.Hour)) {
		return nil, fmt.Errorf("%w: occurredAt predates the session", ErrRejected)
	}

	payload := in.Payload
	if payload == nil {
		payload = map[string]interface{}{}
	}
	raw, err := json.Marshal(payload)
	if err != nil || len(raw) > 16<<10 {
		return nil, fmt.Errorf("%w: payload must be a JSON object under 16 KiB", ErrInvalidEvent)
	}
	if err := checkPlausibility(payload, mapping); err != nil {
		return nil, err
	}

	ev := &model.GameEvent{
		SessionID:     sessionID,
		ClientEventID: uuid.MustParse(in.EventID),
		EventType:     eventType,
		Sequence:      in.Sequence,
		Payload:       payload,
		OccurredAt:    occurredAt,
	}

	var candidate *AwardCandidate
	if mapping != nil {
		candidate = &AwardCandidate{
			TriggerMode: mapping.TriggerMode,
			MaxAwards:   mapping.MaxAwardsPerSession,
			Award: model.Award{
				SessionID:      sessionID,
				UserID:         sctx.Session.UserID,
				GameID:         sctx.Session.GameID,
				EventType:      eventType,
				PointsAction:   mapping.PointsAction,
				IdempotencyKey: "game:" + sessionID.String() + ":event:" + in.EventID,
			},
		}
	}

	award, err := s.repo.Accept(ctx, ev, candidate)
	if err != nil {
		if errors.Is(err, ErrDuplicateEvent) {
			return &Result{Duplicate: true}, nil
		}
		return nil, err
	}
	return &Result{Event: ev, Award: award}, nil
}

// checkPlausibility applies conservative bounds to client-reported values.
// It is not anti-cheat proof; it stops obviously invalid values from reaching
// the Points Engine.
func checkPlausibility(payload map[string]interface{}, mapping *model.EventMapping) error {
	if score, ok := payload["score"]; ok {
		n, ok := numberValue(score)
		if !ok || n < 0 || n > 10_000_000 {
			return fmt.Errorf("%w: score must be a number between 0 and 10000000", ErrRejected)
		}
	}
	if level, ok := payload["level"]; ok {
		n, ok := numberValue(level)
		if !ok || n < 1 || n > 10_000 || n != float64(int64(n)) {
			return fmt.Errorf("%w: level must be an integer between 1 and 10000", ErrRejected)
		}
	}
	if dur, ok := payload["durationSeconds"]; ok {
		n, ok := numberValue(dur)
		if !ok || n < 0 || n > 7*24*3600 {
			return fmt.Errorf("%w: durationSeconds is out of range", ErrRejected)
		}
	}
	return nil
}

func numberValue(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func (s *Service) ListBySession(ctx context.Context, sessionID uuid.UUID) ([]model.GameEvent, error) {
	return s.repo.ListBySession(ctx, sessionID)
}

func (s *Service) AdminList(ctx context.Context, f AdminFilter) ([]model.GameEvent, int, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	return s.repo.AdminList(ctx, f)
}
