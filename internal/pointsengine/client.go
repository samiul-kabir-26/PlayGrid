package pointsengine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

// AwardRequest is the service-to-service award request. Field names should be
// adapted to the real Points Engine contract before production use.
type AwardRequest struct {
	IdempotencyKey string                 `json:"idempotencyKey"`
	UserID         uuid.UUID              `json:"userId"`
	Action         string                 `json:"action"`
	GameID         uuid.UUID              `json:"gameId"`
	SessionID      uuid.UUID              `json:"sessionId"`
	EventID        uuid.UUID              `json:"eventId"`
	EventType      string                 `json:"eventType"`
	OccurredAt     time.Time              `json:"occurredAt"`
	Metadata       map[string]interface{} `json:"metadata,omitempty"`
}

// AwardResult is the normalized response from the Points Engine.
type AwardResult struct {
	Accepted  bool   `json:"accepted"`
	Duplicate bool   `json:"duplicate"`
	Reference string `json:"reference"`
	Message   string `json:"message"`
}

var (
	// ErrPermanent means the request must not be retried.
	ErrPermanent = errors.New("points engine permanently rejected the award")
	// ErrTransient means the request may be retried later.
	ErrTransient = errors.New("points engine is temporarily unavailable")
)

// Client awards points through the external service. The Game Platform never
// calculates points itself.
type Client interface {
	Award(ctx context.Context, req AwardRequest) (*AwardResult, error)
}

// HTTPClient is the production adapter. It is built against a documented,
// configurable endpoint because the real Points Engine contract must be
// confirmed before deployment.
type HTTPClient struct {
	baseURL string
	path    string
	token   string
	client  *http.Client
}

func NewHTTPClient(baseURL, path, token string, timeout time.Duration) *HTTPClient {
	return &HTTPClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		path:    path,
		token:   token,
		client:  &http.Client{Timeout: timeout},
	}
}

func (c *HTTPClient) Award(ctx context.Context, req AwardRequest) (*AwardResult, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("%w: encode award request: %v", ErrPermanent, err)
	}
	url := c.baseURL + c.path
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%w: build request: %v", ErrPermanent, err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Idempotency-Key", req.IdempotencyKey)
	httpReq.Header.Set("X-Request-ID", req.IdempotencyKey)
	if c.token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTransient, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var result AwardResult
		if err := json.Unmarshal(raw, &result); err != nil {
			// A 2xx without a parseable body still means accepted.
			return &AwardResult{Accepted: true, Reference: ""}, nil
		}
		if !result.Accepted && !result.Duplicate {
			result.Accepted = true
		}
		return &result, nil
	}
	if resp.StatusCode == http.StatusConflict && len(raw) > 0 {
		var result AwardResult
		if json.Unmarshal(raw, &result) == nil && result.Duplicate {
			return &result, nil
		}
	}
	if resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, fmt.Errorf("%w: points engine returned %d", ErrTransient, resp.StatusCode)
	}
	msg := strings.TrimSpace(string(raw))
	if len(msg) > 512 {
		msg = msg[:512]
	}
	return nil, fmt.Errorf("%w: status %d: %s", ErrPermanent, resp.StatusCode, msg)
}
