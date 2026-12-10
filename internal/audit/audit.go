package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/example/game-platform/internal/model"
)

type Service struct {
	pool   *pgxpool.Pool
	logger *slog.Logger
}

func NewService(pool *pgxpool.Pool, logger *slog.Logger) *Service {
	return &Service{pool: pool, logger: logger}
}

// Record appends an admin audit entry. Audit failures are logged but never
// break the primary operation.
func (s *Service) Record(ctx context.Context, actor *model.User, action, resourceType, resourceID string, before, after interface{}, ip string) {
	var beforeJSON, afterJSON []byte
	if before != nil {
		beforeJSON, _ = json.Marshal(before)
	}
	if after != nil {
		afterJSON, _ = json.Marshal(after)
	}
	var actorID *uuid.UUID
	if actor != nil {
		actorID = &actor.ID
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO admin_audit_logs (actor_user_id, action, resource_type, resource_id, before_json, after_json, ip_address)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		actorID, action, resourceType, resourceID, nullableJSON(beforeJSON), nullableJSON(afterJSON), ip)
	if err != nil {
		s.logger.Error("write audit log", "error", err, "action", action, "resource", resourceType)
	}
}

func nullableJSON(b []byte) interface{} {
	if len(b) == 0 {
		return nil
	}
	return b
}

func (s *Service) List(ctx context.Context, limit, offset int) ([]model.AuditLog, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM admin_audit_logs").Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count audit logs: %w", err)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, actor_user_id, action, resource_type, resource_id,
		       before_json, after_json, ip_address, created_at
		FROM admin_audit_logs ORDER BY created_at DESC LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list audit logs: %w", err)
	}
	defer rows.Close()

	out := []model.AuditLog{}
	for rows.Next() {
		var a model.AuditLog
		var before, after []byte
		if err := rows.Scan(&a.ID, &a.ActorUserID, &a.Action, &a.ResourceType, &a.ResourceID,
			&before, &after, &a.IPAddress, &a.CreatedAt); err != nil {
			return nil, 0, err
		}
		if len(before) > 0 {
			_ = json.Unmarshal(before, &a.Before)
		}
		if len(after) > 0 {
			_ = json.Unmarshal(after, &a.After)
		}
		out = append(out, a)
	}
	return out, total, rows.Err()
}
