package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type bpsPoolRepository struct{ db *sql.DB }

func NewBPSPoolRepository(db *sql.DB) service.BPSPoolRepository {
	return &bpsPoolRepository{db: db}
}

var (
	errBPSPoolOwner      = infraerrors.BadRequest("BPS_POOL_ACCOUNT_INELIGIBLE", "BPS exit pools require an eligible OpenAI account with Excel BPS enabled")
	errBPSPoolRestricted = infraerrors.Forbidden("BPS_POOL_FORBIDDEN", "BPS exit pool management requires full admin access")
)

// Mirror ExcelEligible and Excel's strictly boolean opt-in. Trim the same Unicode
// whitespace as strings.TrimSpace independently of the database locale.
const bpsTrimChars = `U&'\0009\000A\000B\000C\000D\0020\0085\00A0\1680\2000\2001\2002\2003\2004\2005\2006\2007\2008\2009\200A\2028\2029\202F\205F\3000'`
const bpsAccountEligible = `a.deleted_at IS NULL AND a.platform = 'openai' AND a.type = 'oauth'
	AND a.parent_account_id IS NULL
	AND lower(btrim(coalesce(a.credentials->>'plan_type',''), ` + bpsTrimChars + `) COLLATE "C") <> 'free'
	AND lower(btrim(coalesce(a.credentials->>'auth_mode',''), ` + bpsTrimChars + `) COLLATE "C") NOT IN ('agentidentity','personalaccesstoken','personal_access_token')
	AND lower(btrim(coalesce(a.credentials->>'openai_auth_mode',''), ` + bpsTrimChars + `) COLLATE "C") NOT IN ('agentidentity','personalaccesstoken','personal_access_token')`

const bpsPoolEnabled = `a.extra @> '{"openai_excel_bps":true}'::jsonb`
const bpsPoolEligible = bpsAccountEligible + ` AND ` + bpsPoolEnabled

// The recovery worker must reach the same selected pool while the business
// route is disabled. An operator edit invalidates the stored recovery fence.
const bpsPoolReadable = bpsAccountEligible + ` AND (` + bpsPoolEnabled + ` OR EXISTS (
	SELECT 1 FROM excel_bps_grant_context g WHERE g.account_id = a.id
	AND g.state = 'forbidden' AND g.bps_disabled AND g.active AND g.auto_disable AND g.recovery_probe
	AND g.disable_fence = g.fence AND g.workspace_id = g.current_workspace AND g.user_id = g.current_user_id
))`

func (r *bpsPoolRepository) Get(ctx context.Context, accountID int64) (*service.BPSPoolConfig, error) {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return nil, errBPSPoolRestricted
	}
	var eligible bool
	var cfg service.BPSPoolConfig
	err := r.db.QueryRowContext(ctx, `SELECT `+bpsPoolReadable+`, p.mode, p.proxy_ids, p.lease_seconds
		FROM bps_exit_pools p JOIN accounts a ON a.id = p.account_id WHERE p.account_id = $1`, accountID).
		Scan(&eligible, &cfg.Mode, pq.Array(&cfg.ProxyIDs), &cfg.LeaseSeconds)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !eligible {
		return nil, errBPSPoolOwner
	}
	return &cfg, nil
}

func (r *bpsPoolRepository) Put(ctx context.Context, accountID int64, cfg service.BPSPoolConfig) error {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return errBPSPoolRestricted
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var eligible bool
	err = tx.QueryRowContext(ctx, `SELECT `+bpsPoolEligible+` FROM accounts a WHERE a.id = $1 AND a.deleted_at IS NULL FOR NO KEY UPDATE`, accountID).Scan(&eligible)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrAccountNotFound
	}
	if err != nil {
		return err
	}
	if !eligible {
		return errBPSPoolOwner
	}
	ids := pq.Array(cfg.ProxyIDs)
	var count int
	err = tx.QueryRowContext(ctx, `SELECT count(*) FROM (
		SELECT id FROM proxies WHERE id = ANY($1::bigint[]) AND deleted_at IS NULL
		AND status = 'active' AND (expires_at IS NULL OR expires_at > now()) ORDER BY id FOR SHARE
	) members`, ids).Scan(&count)
	if err != nil {
		return err
	}
	if count != len(cfg.ProxyIDs) {
		return infraerrors.BadRequest("BPS_PROXY_UNAVAILABLE", "Select active, unexpired local proxy records")
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO bps_exit_pools(account_id, mode, proxy_ids, lease_seconds)
		VALUES ($1, $2, $3, $4) ON CONFLICT (account_id) DO UPDATE SET
		mode = EXCLUDED.mode, proxy_ids = EXCLUDED.proxy_ids, lease_seconds = EXCLUDED.lease_seconds`, accountID, cfg.Mode, ids, cfg.LeaseSeconds)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (r *bpsPoolRepository) Delete(ctx context.Context, accountID int64) error {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return errBPSPoolRestricted
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM bps_exit_pools WHERE account_id = $1`, accountID)
	return err
}

func (r *bpsPoolRepository) ListAccountIDs(ctx context.Context, afterID int64, limit int) ([]int64, error) {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return nil, errBPSPoolRestricted
	}
	rows, err := r.db.QueryContext(ctx, `SELECT p.account_id FROM bps_exit_pools p JOIN accounts a ON a.id = p.account_id
		WHERE p.account_id > $1 AND `+bpsPoolReadable+` ORDER BY p.account_id LIMIT $2`, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return ids, nil
}
