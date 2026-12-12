package model

import (
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Roles
const (
	RoleUser       = "USER"
	RoleSuperAdmin = "SUPER_ADMIN"
	RoleGameAdmin  = "GAME_ADMIN"
	RoleGameReview = "GAME_REVIEWER"
	RoleAnalyst    = "ANALYST"
)

// Game lifecycle states
const (
	GameDraft         = "DRAFT"
	GameUploaded      = "UPLOADED"
	GameValidating    = "VALIDATING"
	GameRejected      = "REJECTED"
	GameConfiguration = "CONFIGURATION"
	GameReview        = "REVIEW"
	GamePublished     = "PUBLISHED"
	GameUnpublished   = "UNPUBLISHED"
	GameArchived      = "ARCHIVED"
)

// Version states
const (
	VersionUploaded   = "UPLOADED"
	VersionValidating = "VALIDATING"
	VersionReady      = "READY"
	VersionRejected   = "REJECTED"
)

// Session states
const (
	SessionActive    = "ACTIVE"
	SessionCompleted = "COMPLETED"
	SessionExpired   = "EXPIRED"
	SessionAbandoned = "ABANDONED"
)

// Policy states
const (
	PolicyDraft      = "DRAFT"
	PolicyActive     = "ACTIVE"
	PolicySuperseded = "SUPERSEDED"
)

// Outbox states
const (
	OutboxPending    = "PENDING"
	OutboxProcessing = "PROCESSING"
	OutboxProcessed  = "PROCESSED"
	OutboxFailed     = "FAILED"
	OutboxDead       = "DEAD"
)

type User struct {
	ID           uuid.UUID `json:"id"`
	Email        string    `json:"email"`
	DisplayName  string    `json:"displayName"`
	PasswordHash string    `json:"-"`
	Role         string    `json:"role"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type Category struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	SortOrder int       `json:"sortOrder"`
	Status    string    `json:"status"`
}

type Game struct {
	ID                    uuid.UUID  `json:"id"`
	Name                  string     `json:"name"`
	Slug                  string     `json:"slug"`
	ShortDescription      string     `json:"shortDescription"`
	Description           string     `json:"description"`
	CategoryID            *uuid.UUID `json:"categoryId"`
	CategoryName          string     `json:"categoryName,omitempty"`
	ThumbnailURL          string     `json:"thumbnailUrl"`
	Developer             string     `json:"developer"`
	AgeRating             string     `json:"ageRating"`
	Orientation           string     `json:"orientation"`
	Instructions          string     `json:"instructions"`
	EstimatedPlayDuration string     `json:"estimatedPlayDuration"`
	Tags                  []string   `json:"tags"`
	Status                string     `json:"status"`
	IsFeatured            bool       `json:"isFeatured"`
	SortOrder             int        `json:"sortOrder"`
	ActiveVersionID       *uuid.UUID `json:"activeVersionId"`
	ActiveVersion         string     `json:"activeVersion,omitempty"`
	CreatedBy             *uuid.UUID `json:"createdBy"`
	PublishedAt           *time.Time `json:"publishedAt"`
	CreatedAt             time.Time  `json:"createdAt"`
	UpdatedAt             time.Time  `json:"updatedAt"`
	PointsEnabled         bool       `json:"pointsEnabled"`
}

type GameVersion struct {
	ID               uuid.UUID              `json:"id"`
	GameID           uuid.UUID              `json:"gameId"`
	Version          string                 `json:"version"`
	Manifest         map[string]interface{} `json:"manifest"`
	StoragePrefix    string                 `json:"-"`
	EntryPath        string                 `json:"entryPath"`
	Checksum         string                 `json:"checksum"`
	SizeBytes        int64                  `json:"sizeBytes"`
	Status           string                 `json:"status"`
	ValidationErrors []string               `json:"validationErrors"`
	SDKVersion       string                 `json:"sdkVersion"`
	CreatedBy        *uuid.UUID             `json:"createdBy"`
	CreatedAt        time.Time              `json:"createdAt"`
}

type PointsPolicy struct {
	ID            uuid.UUID    `json:"id"`
	GameID        uuid.UUID    `json:"gameId"`
	GameVersionID *uuid.UUID   `json:"gameVersionId"`
	Version       int          `json:"version"`
	Enabled       bool         `json:"enabled"`
	Configuration PolicyConfig `json:"configuration"`
	Status        string       `json:"status"`
	CreatedBy     *uuid.UUID   `json:"createdBy"`
	ApprovedBy    *uuid.UUID   `json:"approvedBy"`
	EffectiveAt   *time.Time   `json:"effectiveAt"`
	CreatedAt     time.Time    `json:"createdAt"`
}

type GameSession struct {
	ID                uuid.UUID              `json:"id"`
	UserID            uuid.UUID              `json:"userId"`
	GameID            uuid.UUID              `json:"gameId"`
	GameVersionID     uuid.UUID              `json:"gameVersionId"`
	PointsPolicyID    *uuid.UUID             `json:"pointsPolicyId"`
	LaunchTokenHash   string                 `json:"-"`
	Status            string                 `json:"status"`
	StartedAt         time.Time              `json:"startedAt"`
	EndedAt           *time.Time             `json:"endedAt"`
	ExpiresAt         time.Time              `json:"expiresAt"`
	LastEventSequence int                    `json:"lastEventSequence"`
	EventCount        int                    `json:"eventCount"`
	MaxEvents         int                    `json:"maxEvents"`
	Metadata          map[string]interface{} `json:"metadata"`
	CreatedAt         time.Time              `json:"createdAt"`
	UpdatedAt         time.Time              `json:"updatedAt"`
}

type GameEvent struct {
	ID               uuid.UUID              `json:"id"`
	SessionID        uuid.UUID              `json:"sessionId"`
	ClientEventID    uuid.UUID              `json:"clientEventId"`
	EventType        string                 `json:"eventType"`
	Sequence         int                    `json:"sequence"`
	Payload          map[string]interface{} `json:"payload"`
	OccurredAt       time.Time              `json:"occurredAt"`
	ReceivedAt       time.Time              `json:"receivedAt"`
	ValidationStatus string                 `json:"validationStatus"`
	RejectionReason  string                 `json:"rejectionReason,omitempty"`
}

type Award struct {
	ID                    uuid.UUID  `json:"id"`
	GameEventID           uuid.UUID  `json:"gameEventId"`
	SessionID             uuid.UUID  `json:"sessionId"`
	UserID                uuid.UUID  `json:"userId"`
	GameID                uuid.UUID  `json:"gameId"`
	EventType             string     `json:"eventType"`
	PointsAction          string     `json:"pointsAction"`
	IdempotencyKey        string     `json:"idempotencyKey"`
	Status                string     `json:"status"`
	AttemptCount          int        `json:"attemptCount"`
	NextAttemptAt         time.Time  `json:"nextAttemptAt"`
	LastError             string     `json:"lastError,omitempty"`
	PointsEngineReference string     `json:"pointsEngineReference,omitempty"`
	ProcessedAt           *time.Time `json:"processedAt"`
	CreatedAt             time.Time  `json:"createdAt"`
	UpdatedAt             time.Time  `json:"updatedAt"`
}

type AuditLog struct {
	ID           uuid.UUID   `json:"id"`
	ActorUserID  *uuid.UUID  `json:"actorUserId"`
	Action       string      `json:"action"`
	ResourceType string      `json:"resourceType"`
	ResourceID   string      `json:"resourceId"`
	Before       interface{} `json:"before,omitempty"`
	After        interface{} `json:"after,omitempty"`
	IPAddress    string      `json:"ipAddress"`
	CreatedAt    time.Time   `json:"createdAt"`
}

// gameTransitions defines the only allowed lifecycle moves.
var gameTransitions = map[string][]string{
	GameDraft:         {GameUploaded, GameArchived},
	GameUploaded:      {GameValidating, GameArchived},
	GameValidating:    {GameConfiguration, GameRejected, GameArchived},
	GameRejected:      {GameUploaded, GameArchived},
	GameConfiguration: {GameReview, GameArchived},
	GameReview:        {GamePublished, GameDraft, GameRejected},
	GamePublished:     {GameUnpublished, GameArchived},
	GameUnpublished:   {GamePublished, GameConfiguration, GameArchived},
	GameArchived:      {},
}

// CanTransitionGame reports whether from -> to is a valid lifecycle move.
func CanTransitionGame(from, to string) bool {
	for _, allowed := range gameTransitions[from] {
		if allowed == to {
			return true
		}
	}
	return false
}

// ValidateGameTransition returns an error describing an illegal move.
func ValidateGameTransition(from, to string) error {
	if _, ok := gameTransitions[from]; !ok {
		return fmt.Errorf("unknown game status %q", from)
	}
	if !CanTransitionGame(from, to) {
		return fmt.Errorf("invalid game status transition %s -> %s", from, to)
	}
	return nil
}

// Standard event types the platform knows how to validate. Games may emit
// custom types only when enabled by their points policy.
var standardEventTypes = map[string]bool{
	"game_ready":      true,
	"game_start":      true,
	"game_pause":      true,
	"game_resume":     true,
	"level_completed": true,
	"score_submitted": true,
	"game_completed":  true,
	"game_failed":     true,
	"game_exit":       true,
	"game_error":      true,
}

func IsStandardEventType(t string) bool { return standardEventTypes[t] }
