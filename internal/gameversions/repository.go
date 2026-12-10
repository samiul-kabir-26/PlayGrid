package gameversions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/example/game-platform/internal/model"
)

var ErrNotFound = errors.New("game version not found")

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

func (r *Repository) Create(ctx context.Context, v *model.GameVersion) error {
	manifest, err := json.Marshal(v.Manifest)
	if err != nil {
		return fmt.Errorf("encode manifest: %w", err)
	}
	errs, _ := json.Marshal(v.ValidationErrors)
	err = r.pool.QueryRow(ctx, `
		INSERT INTO game_versions (id, game_id, version, manifest_json, storage_prefix,
			entry_path, checksum, size_bytes, status, validation_errors, sdk_version, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		RETURNING created_at`,
		v.ID, v.GameID, v.Version, manifest, v.StoragePrefix, v.EntryPath, v.Checksum,
		v.SizeBytes, v.Status, errs, v.SDKVersion, v.CreatedBy,
	).Scan(&v.CreatedAt)
	if err != nil {
		return fmt.Errorf("create game version: %w", err)
	}
	return nil
}

func (r *Repository) ByID(ctx context.Context, id uuid.UUID) (*model.GameVersion, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT id, game_id, version, manifest_json, storage_prefix, entry_path,
		       checksum, size_bytes, status, validation_errors, sdk_version,
		       created_by, created_at
		FROM game_versions WHERE id=$1`, id)
	v, err := scanVersion(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("load game version: %w", err)
	}
	return v, nil
}

func (r *Repository) ListByGame(ctx context.Context, gameID uuid.UUID) ([]model.GameVersion, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, game_id, version, manifest_json, storage_prefix, entry_path,
		       checksum, size_bytes, status, validation_errors, sdk_version,
		       created_by, created_at
		FROM game_versions WHERE game_id=$1 ORDER BY created_at DESC`, gameID)
	if err != nil {
		return nil, fmt.Errorf("list game versions: %w", err)
	}
	defer rows.Close()
	out := []model.GameVersion{}
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *v)
	}
	return out, rows.Err()
}

func (r *Repository) LatestReady(ctx context.Context, gameID uuid.UUID) (*model.GameVersion, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT id, game_id, version, manifest_json, storage_prefix, entry_path,
		       checksum, size_bytes, status, validation_errors, sdk_version,
		       created_by, created_at
		FROM game_versions WHERE game_id=$1 AND status='READY'
		ORDER BY created_at DESC LIMIT 1`, gameID)
	v, err := scanVersion(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("load latest ready version: %w", err)
	}
	return v, nil
}

// FinishValidation records the result of validating an uploaded bundle.
func (r *Repository) FinishValidation(ctx context.Context, v *model.GameVersion) error {
	manifest, err := json.Marshal(v.Manifest)
	if err != nil {
		return fmt.Errorf("encode manifest: %w", err)
	}
	errs, _ := json.Marshal(v.ValidationErrors)
	_, err = r.pool.Exec(ctx, `
		UPDATE game_versions SET manifest_json=$2, entry_path=$3, checksum=$4,
		       size_bytes=$5, status=$6, validation_errors=$7, sdk_version=$8
		WHERE id=$1`,
		v.ID, manifest, v.EntryPath, v.Checksum, v.SizeBytes, v.Status, errs, v.SDKVersion)
	if err != nil {
		return fmt.Errorf("finish version validation: %w", err)
	}
	return nil
}

func scanVersion(row pgx.Row) (*model.GameVersion, error) {
	var v model.GameVersion
	var manifest, errs []byte
	if err := row.Scan(&v.ID, &v.GameID, &v.Version, &manifest, &v.StoragePrefix,
		&v.EntryPath, &v.Checksum, &v.SizeBytes, &v.Status, &errs,
		&v.SDKVersion, &v.CreatedBy, &v.CreatedAt); err != nil {
		return nil, err
	}
	if len(manifest) > 0 {
		_ = json.Unmarshal(manifest, &v.Manifest)
	}
	if len(errs) > 0 {
		_ = json.Unmarshal(errs, &v.ValidationErrors)
	}
	if v.ValidationErrors == nil {
		v.ValidationErrors = []string{}
	}
	return &v, nil
}
