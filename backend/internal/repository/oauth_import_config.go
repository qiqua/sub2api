package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type oauthImportConfigRepository struct {
	db *sql.DB
}

func NewOAuthImportConfigRepository(db *sql.DB) service.OAuthImportConfigRepository {
	return &oauthImportConfigRepository{db: db}
}

func readOAuthImportPolicy(ctx context.Context, query interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, platform, statement string) (service.OAuthImportPolicy, error) {
	policy := service.DefaultOAuthImportPolicy()
	if err := service.CheckOAuthImportAccess(ctx); err != nil {
		return policy, err
	}
	if !service.SupportsOAuthImportPolicy(platform) {
		return policy, infraerrors.BadRequest("INVALID_OAUTH_IMPORT_PLATFORM", "Unsupported OAuth platform")
	}
	var raw []byte
	err := query.QueryRowContext(ctx, statement, platform).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return policy, nil
	}
	if err != nil {
		return policy, err
	}
	if err := json.Unmarshal(raw, &policy); err != nil {
		return policy, err
	}
	return policy, policy.Validate(platform)
}

const selectImportConfig = `SELECT policy FROM oauth_import_configs WHERE platform = $1`

func (r *oauthImportConfigRepository) GetPolicy(ctx context.Context, platform string) (service.OAuthImportPolicy, error) {
	return readOAuthImportPolicy(ctx, r.db, platform, selectImportConfig)
}

func validateOAuthImportGroups(ctx context.Context, tx *sql.Tx, platform string, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM groups WHERE id = ANY($1) AND platform = $2 AND status = 'active' AND deleted_at IS NULL ORDER BY id FOR SHARE`, pq.Array(ids), platform)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	count := 0
	for rows.Next() {
		count++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if count != len(ids) {
		return infraerrors.BadRequest("INVALID_OAUTH_IMPORT_GROUPS", "Each selected group must be active and belong to this platform")
	}
	return nil
}

func loadOAuthImportPolicy(ctx context.Context, tx *sql.Tx, platform string) (service.OAuthImportPolicy, error) {
	policy, err := readOAuthImportPolicy(ctx, tx, platform, selectImportConfig+" FOR SHARE")
	if err == nil && policy.Enabled {
		err = validateOAuthImportGroups(ctx, tx, platform, policy.GroupIDs)
	}
	return policy, err
}

func (r *oauthImportConfigRepository) PatchPolicy(ctx context.Context, platform string, patch map[string]json.RawMessage) (service.OAuthImportPolicy, error) {
	var policy service.OAuthImportPolicy
	if err := service.CheckOAuthImportAccess(ctx); err != nil {
		return policy, err
	}
	if !service.SupportsOAuthImportPolicy(platform) {
		return policy, infraerrors.BadRequest("INVALID_OAUTH_IMPORT_PLATFORM", "Unsupported OAuth platform")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return policy, err
	}
	defer func() { _ = tx.Rollback() }()
	// The row lock serializes partial saves, including concurrent first-time edits.
	if _, err := tx.ExecContext(ctx, `INSERT INTO oauth_import_configs (platform) VALUES ($1) ON CONFLICT (platform) DO NOTHING`, platform); err != nil {
		return policy, err
	}
	policy, err = readOAuthImportPolicy(ctx, tx, platform, selectImportConfig+" FOR UPDATE")
	if err != nil {
		return policy, err
	}
	if err := policy.Patch(platform, patch); err != nil {
		return policy, err
	}
	if err := validateOAuthImportGroups(ctx, tx, platform, policy.GroupIDs); err != nil {
		return policy, err
	}
	raw, err := json.Marshal(policy)
	if err != nil {
		return policy, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE oauth_import_configs SET policy = $2::jsonb WHERE platform = $1`, platform, string(raw)); err != nil {
		return policy, err
	}
	return policy, tx.Commit()
}
