package repository

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type excelAuthorizationRepository struct{ db *sql.DB }

func NewExcelAuthorizationRepository(db *sql.DB) service.ExcelStore {
	return &excelAuthorizationRepository{db: db}
}

type excelConnection interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}
type excelConnectionKey struct{}

func (r *excelAuthorizationRepository) connection(ctx context.Context) excelConnection {
	if c, ok := ctx.Value(excelConnectionKey{}).(*sql.Conn); ok {
		return c
	}
	return r.db
}

func (r *excelAuthorizationRepository) transaction(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := r.connection(ctx).BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func excelFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrExcelConflict
	}
	return err
}

func (r *excelAuthorizationRepository) Load(ctx context.Context, id int64) (*service.ExcelGrantRow, error) {
	var row service.ExcelGrantRow
	var expires sql.NullTime
	err := r.connection(ctx).QueryRowContext(ctx, `SELECT version,ciphertext,state,workspace_id,user_id,expires_at,fence FROM excel_bps_grant_context WHERE account_id=$1`, id).Scan(&row.Version, &row.Ciphertext, &row.State, &row.AccountID, &row.UserID, &expires, &row.Fence)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	row.ExpiresAt = expires.Time
	return &row, nil
}

func (r *excelAuthorizationRepository) WithRefreshLock(ctx context.Context, id int64, fn func(context.Context) error) error {
	conn, err := r.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	const lockKey = `hashtextextended('excel:grant:' || $1::text,0)`
	var acquired bool
	if err = conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock(`+lockKey+`)`, id).Scan(&acquired); err != nil {
		return err
	}
	if !acquired {
		return service.ErrExcelConflict
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		var released bool
		if err := conn.QueryRowContext(cleanup, `SELECT pg_advisory_unlock(`+lockKey+`)`, id).Scan(&released); err != nil || !released {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	return fn(context.WithValue(ctx, excelConnectionKey{}, conn))
}

func excelEvent(ctx context.Context, tx *sql.Tx, id int64, event string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO excel_bps_events(account_id,event) VALUES ($1,$2)`, id, event)
	return err
}

func (r *excelAuthorizationRepository) History(ctx context.Context, id int64) ([]service.ExcelEvent, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT event,at FROM excel_bps_events WHERE account_id=$1 ORDER BY id DESC LIMIT 50`, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var events []service.ExcelEvent
	for rows.Next() {
		var e service.ExcelEvent
		if err := rows.Scan(&e.Event, &e.At); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

func (r *excelAuthorizationRepository) Preparation(ctx context.Context, id int64) (p service.ExcelPreparation, err error) {
	err = r.connection(ctx).QueryRowContext(ctx, `SELECT COALESCE((
		SELECT s.plan_id FROM quality_bps_policy_state s
		JOIN scheduled_test_plans plan ON plan.id=s.plan_id AND plan.enabled AND plan.quality_epoch=s.rule_epoch
		JOIN accounts a ON a.id=s.account_id AND a.quality_config_epoch=s.account_epoch
		JOIN settings policy ON policy.key='excel_bps_policy' AND policy.value::jsonb @> '{"enabled":true}'
		WHERE s.account_id=$1 AND s.authorization_requested AND a.schedulable AND a.status='active'
		AND a.deleted_at IS NULL AND NOT COALESCE(a.extra @> '{"openai_excel_bps":true}',false)
		AND NOT COALESCE(a.extra ? 'openai_excel_bps_403_disabled_at',false)
		ORDER BY s.plan_id LIMIT 1),0),
		EXISTS(SELECT 1 FROM excel_bps_pending WHERE account_id=$1 AND expires_at>clock_timestamp())`, id).
		Scan(&p.PlanID, &p.AwaitingCallback)
	return p, err
}

func (r *excelAuthorizationRepository) PutPending(ctx context.Context, id, actor int64, digest, ct string, until time.Time) error {
	return r.transaction(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO excel_bps_pending(account_id,actor_id,digest,ciphertext,expires_at) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT(account_id,actor_id) DO UPDATE SET digest=excluded.digest,ciphertext=excluded.ciphertext,expires_at=excluded.expires_at`, id, actor, digest, ct, until)
		if err != nil {
			return err
		}
		return excelEvent(ctx, tx, id, "preparing")
	})
}

func (r *excelAuthorizationRepository) TakePending(ctx context.Context, id, actor int64, digest string) (string, error) {
	var ct string
	err := r.connection(ctx).QueryRowContext(ctx, `DELETE FROM excel_bps_pending WHERE account_id=$1 AND actor_id=$2 AND digest=$3 AND expires_at>clock_timestamp() RETURNING ciphertext`, id, actor, digest).Scan(&ct)
	return ct, excelFound(err)
}

const excelAccountIdentitySQL = `SELECT coalesce(credentials->>'chatgpt_account_id',''),coalesce(credentials->>'chatgpt_user_id',''),
	platform='openai' AND type='oauth' AND parent_account_id IS NULL AND lower(trim(coalesce(credentials->>'plan_type',''))) <> 'free'
	AND lower(trim(coalesce(credentials->>'auth_mode',''))) NOT IN ('agentidentity','personalaccesstoken','personal_access_token')
	AND lower(trim(coalesce(credentials->>'openai_auth_mode',''))) NOT IN ('agentidentity','personalaccesstoken','personal_access_token')
	FROM accounts WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`

func (r *excelAuthorizationRepository) Save(ctx context.Context, id, version int64, row service.ExcelGrantRow, event string) error {
	return r.transaction(ctx, func(tx *sql.Tx) error {
		var workspace, user, state string
		var eligible bool
		if err := tx.QueryRowContext(ctx, excelAccountIdentitySQL, id).Scan(&workspace, &user, &eligible); err != nil {
			return excelFound(err)
		}
		var current int64
		err := tx.QueryRowContext(ctx, `SELECT state,version FROM excel_bps_grants WHERE account_id=$1 FOR UPDATE`, id).Scan(&state, &current)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if current != version {
			return service.ErrExcelConflict
		}
		var expiry any
		switch event {
		case "authorized", "refreshed":
			if !eligible || workspace == "" || user == "" || workspace != row.AccountID || user != row.UserID || row.Ciphertext == "" || row.ExpiresAt.IsZero() {
				return service.ErrExcelConflict
			}
			if event == "authorized" && row.State != "ready" || event == "refreshed" && (state != row.State || state != "ready" && state != "forbidden") {
				return service.ErrExcelConflict
			}
			expiry = row.ExpiresAt
		case "rejected", "revoked":
			if row.State != event || row.Ciphertext != "" || event == "rejected" && current != 0 && state != "ready" && state != "forbidden" {
				return service.ErrExcelConflict
			}
		default:
			return service.ErrExcelConflict
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO excel_bps_grants(account_id,workspace_id,user_id,version,state,ciphertext,expires_at) VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT(account_id) DO UPDATE SET workspace_id=excluded.workspace_id,user_id=excluded.user_id,version=excluded.version,
			state=excluded.state,ciphertext=excluded.ciphertext,expires_at=excluded.expires_at,
			disable_fence=CASE WHEN excluded.state='forbidden' THEN excel_bps_grants.disable_fence END,
			next_probe_at=CASE WHEN excluded.state='forbidden' THEN excel_bps_grants.next_probe_at END,
			claim_until=CASE WHEN excluded.state='forbidden' THEN excel_bps_grants.claim_until END`, id, row.AccountID, row.UserID, current+1, row.State, row.Ciphertext, expiry)
		if err != nil {
			return err
		}
		if event != "refreshed" {
			if _, err = tx.ExecContext(ctx, `DELETE FROM excel_bps_pending WHERE account_id=$1`, id); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `UPDATE quality_bps_policy_state SET authorization_requested=false WHERE account_id=$1 AND authorization_requested`, id); err != nil {
				return err
			}
		}
		return excelEvent(ctx, tx, id, event)
	})
}

func (r *excelAuthorizationRepository) UpdatePolicy(ctx context.Context, patch service.ExcelPolicyPatch) (service.ExcelPolicy, error) {
	var policy service.ExcelPolicy
	err := r.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key='excel_bps_policy' FOR UPDATE`).Scan(&raw); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &policy); err != nil {
			return err
		}
		if patch.Enabled != nil {
			policy.Enabled = *patch.Enabled
		}
		if patch.AutoDisable403 != nil {
			policy.AutoDisable403 = *patch.AutoDisable403
		}
		if patch.AutoMoveOn403 != nil {
			policy.AutoMoveOn403 = *patch.AutoMoveOn403
		}
		if patch.RecoveryProbe != nil {
			policy.RecoveryProbe = *patch.RecoveryProbe
		}
		if patch.RecoveryGroupID != nil {
			policy.RecoveryGroupID = *patch.RecoveryGroupID
			if policy.RecoveryGroupID < 0 {
				return service.ErrExcelConflict
			}
			if policy.RecoveryGroupID > 0 {
				var id int64
				if err := tx.QueryRowContext(ctx, `SELECT id FROM groups WHERE id=$1 AND platform='openai' AND status='active' AND deleted_at IS NULL FOR SHARE`, policy.RecoveryGroupID).Scan(&id); err != nil {
					return excelFound(err)
				}
			}
		}
		raw, err := json.Marshal(policy)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE settings SET value=(value::jsonb || $1::jsonb)::text,updated_at=clock_timestamp() WHERE key='excel_bps_policy' AND NOT value::jsonb @> $1::jsonb`, string(raw))
		return err
	})
	return policy, err
}
