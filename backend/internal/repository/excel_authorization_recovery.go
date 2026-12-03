package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// Account, policy and group writers must serialize with the fence check and the resulting write.
func lockExcelContext(ctx context.Context, tx *sql.Tx, id int64) error {
	var key int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM accounts WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&key); err != nil {
		return excelFound(err)
	}
	var policy string
	if err := tx.QueryRowContext(ctx, `SELECT key FROM settings WHERE key='excel_bps_policy' FOR SHARE`).Scan(&policy); err != nil {
		return excelFound(err)
	}
	if _, err := tx.ExecContext(ctx, `SELECT id FROM groups WHERE id IN (
		SELECT group_id FROM account_groups WHERE account_id=$1 UNION ALL
		SELECT excel_bps_target(extra) FROM accounts WHERE id=$1 UNION ALL
		SELECT excel_bps_explicit_target(extra->'openai_excel_bps_403_target_group_id') FROM accounts WHERE id=$1
	) ORDER BY id FOR SHARE`, id); err != nil {
		return err
	}
	return excelFound(tx.QueryRowContext(ctx, `SELECT account_id FROM excel_bps_grants WHERE account_id=$1 FOR UPDATE`, id).Scan(&key))
}

const excelPermissionContext = `c.active AND c.workspace_id=c.current_workspace AND c.user_id=c.current_user_id
	AND c.policy @> '{"enabled":true}' AND c.expires_at>clock_timestamp()`

// A move may be rejected independently of the disable action. Never remove the source bindings
// until the destination has passed its own policy and quality checks under the group lock.
func excelGroupAllowed(ctx context.Context, tx *sql.Tx, id, target int64, model string, allowComposite bool) (bool, error) {
	var allowed bool
	err := tx.QueryRowContext(ctx, `SELECT ($2::bigint=0 OR EXISTS (
		SELECT 1 FROM groups g JOIN accounts a ON a.id=$1 WHERE g.id=$2 AND g.deleted_at IS NULL AND g.status='active'
		AND (g.platform='openai' OR ($4 AND g.platform='composite'))
		AND (NOT g.require_privacy_set OR a.extra->>'privacy_mode'='training_off')))
		AND NOT EXISTS (SELECT 1 FROM account_quality_holds WHERE account_id=$1 AND
		(kind='pause' OR (kind='model' AND target=$3) OR (kind='group' AND target=$2::bigint::text)))`, id, target, model, allowComposite).Scan(&allowed)
	return allowed, err
}

func moveExcel403Groups(ctx context.Context, tx *sql.Tx, id, target int64, model string, allowComposite bool) error {
	allowed, err := excelGroupAllowed(ctx, tx, id, target, model, allowComposite)
	if err != nil || !allowed {
		return err
	}
	var old []int64
	if err := tx.QueryRowContext(ctx, `SELECT ARRAY(SELECT group_id FROM account_groups WHERE account_id=$1 ORDER BY group_id FOR UPDATE)`, id).Scan(pq.Array(&old)); err != nil {
		return err
	}
	if (len(old) == 0 && target == 0) || (len(old) == 1 && old[0] == target) {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM account_groups WHERE account_id=$1 AND group_id<>$2`, id, target); err != nil {
		return err
	}
	if target > 0 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO account_groups(account_id,group_id,priority) VALUES($1,$2,1) ON CONFLICT DO NOTHING`, id, target); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE accounts SET extra=extra || jsonb_build_object('openai_excel_bps_403_moved_at',clock_timestamp(), 'openai_excel_bps_403_moved_group_id',$2::bigint), updated_at=clock_timestamp() WHERE id=$1`, id, target); err != nil {
		return err
	}
	if err := excelEvent(ctx, tx, id, "moved_403"); err != nil {
		return err
	}
	return enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountGroupsChanged, &id, nil, buildSchedulerGroupPayload(mergeGroupIDs(old, []int64{target})))
}

func (r *excelAuthorizationRepository) Disable403(ctx context.Context, id, version int64, fence, model string, allowComposite bool) error {
	return r.transaction(ctx, func(tx *sql.Tx) error {
		if err := lockExcelContext(ctx, tx, id); err != nil {
			return err
		}
		var disable, move bool
		var target sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT c.auto_disable AND c.policy @> '{"auto_disable_403":true}',
			c.auto_move AND c.policy @> '{"auto_move_on_403":true}', c.move_target
			FROM excel_bps_grant_context c WHERE c.account_id=$1 AND c.version=$2 AND c.fence=$3 AND c.state='ready'
			AND c.bps_enabled AND `+excelPermissionContext, id, version, fence).Scan(&disable, &move, &target)
		if err != nil {
			return excelFound(err)
		}
		if move && target.Valid {
			if err := moveExcel403Groups(ctx, tx, id, target.Int64, model, allowComposite); err != nil {
				return err
			}
		}
		if !disable {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE accounts SET extra=jsonb_set(extra,'{openai_excel_bps}','false'),updated_at=clock_timestamp() WHERE id=$1`, id); err != nil {
			return err
		}
		// Record the post-action fence, after both the group and option triggers have run.
		if _, err := tx.ExecContext(ctx, `UPDATE excel_bps_grants g SET state='forbidden',version=g.version+1,disable_fence=c.fence,denied_model=$2,
			next_probe_at=clock_timestamp()+c.probe_interval,claim_until=NULL,probe_started=false FROM excel_bps_grant_context c
			WHERE g.account_id=$1 AND c.account_id=g.account_id`, id, model); err != nil {
			return err
		}
		if err := excelEvent(ctx, tx, id, "disabled_403"); err != nil {
			return err
		}
		return enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &id, nil, nil)
	})
}

const excelRecoverable = excelPermissionContext + ` AND c.state='forbidden' AND c.bps_disabled AND c.recovery_probe AND c.auto_disable
	AND c.policy @> '{"auto_disable_403":true,"recovery_probe":true}' AND c.disable_fence=c.fence AND c.denied_model<>''
	AND NOT EXISTS (SELECT 1 FROM account_quality_holds h WHERE h.account_id=c.account_id AND
		(h.kind IN ('pause','group') OR (h.kind='model' AND h.target=c.denied_model)))
	AND EXISTS (SELECT 1 FROM accounts a WHERE a.id=c.account_id AND coalesce(a.rate_limit_reset_at,'-infinity')<=clock_timestamp()
		AND coalesce(a.temp_unschedulable_until,'-infinity')<=clock_timestamp() AND coalesce(a.overload_until,'-infinity')<=clock_timestamp()
		AND (a.extra @> '{"openai_excel_bps_all_models":true}' OR a.extra->'openai_excel_bps_models' @> jsonb_build_array(c.denied_model)))`

const excelClaimDue = `c.next_probe_at<=clock_timestamp() AND coalesce(c.claim_until,'-infinity')<=clock_timestamp()`

func (r *excelAuthorizationRepository) ClaimProbes(ctx context.Context, limit int) ([]service.ExcelProbeClaim, error) {
	if limit <= 0 || limit > 32 {
		return nil, service.ErrExcelConflict
	}
	var claims []service.ExcelProbeClaim
	// Page past rejected candidates (e.g. retired models) so they can't starve later accounts.
	var due time.Time
	var lastID int64
	for len(claims) < limit {
		type candidate struct {
			id  int64
			due time.Time
		}
		rows, err := r.db.QueryContext(ctx, `SELECT c.account_id,c.next_probe_at FROM excel_bps_grant_context c WHERE `+excelRecoverable+` AND `+excelClaimDue+`
			AND (c.next_probe_at,c.account_id)>($1,$2) ORDER BY c.next_probe_at,c.account_id LIMIT 32`, due, lastID)
		if err != nil {
			return claims, err
		}
		var candidates []candidate
		for rows.Next() {
			var c candidate
			if err = rows.Scan(&c.id, &c.due); err != nil {
				_ = rows.Close()
				return claims, err
			}
			candidates = append(candidates, c)
		}
		err = rows.Err()
		if closeErr := rows.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return claims, err
		}
		for _, cand := range candidates {
			due, lastID = cand.due, cand.id
			c, err := r.ClaimProbe(ctx, cand.id)
			if errors.Is(err, service.ErrExcelConflict) {
				continue
			}
			if err != nil {
				return claims, err
			}
			claims = append(claims, c)
			if len(claims) == limit {
				return claims, nil
			}
		}
		if len(candidates) < 32 {
			break
		}
	}
	return claims, nil
}

// All three probe transitions recheck the same live scope under the same locks. Only
// the lease predicate differs between acquiring it, consuming it, and committing success.
func excelProbeContext(ctx context.Context, tx *sql.Tx, id int64, guard string, args ...any) (model string, target int64, err error) {
	if err = lockExcelContext(ctx, tx, id); err != nil {
		return
	}
	var accountTarget, globalTarget int64
	err = tx.QueryRowContext(ctx, `SELECT c.denied_model,c.account_target,CASE WHEN NOT c.policy ? 'recovery_group_id' THEN 0
		ELSE coalesce(excel_bps_explicit_target(c.policy->'recovery_group_id'),-1) END
		FROM excel_bps_grant_context c WHERE c.account_id=$1 AND `+excelRecoverable+` AND `+guard, append([]any{id}, args...)...).Scan(&model, &accountTarget, &globalTarget)
	if err != nil {
		return "", 0, excelFound(err)
	}
	a, err := loadBPSAccount(ctx, tx, id)
	if err != nil {
		return "", 0, err
	}
	if !service.ExcelProbeModelSupported(a, model) || a.GetModelRateLimitRemainingTime(model) > 0 || a.GetModelRateLimitRemainingTime("bps:"+model) > 0 {
		return "", 0, service.ErrExcelConflict
	}
	if accountTarget < 0 || globalTarget < 0 || (accountTarget > 0 && globalTarget > 0 && accountTarget != globalTarget) {
		return "", 0, service.ErrExcelConflict
	}
	if accountTarget > 0 && globalTarget > 0 {
		allowed, err := excelGroupAllowed(ctx, tx, id, accountTarget, model, false)
		if err != nil {
			return "", 0, err
		}
		if !allowed {
			return "", 0, service.ErrExcelConflict
		}
		target = accountTarget
	}
	return model, target, nil
}

func (r *excelAuthorizationRepository) ClaimProbe(ctx context.Context, id int64) (service.ExcelProbeClaim, error) {
	claim := service.ExcelProbeClaim{AccountID: id}
	err := r.transaction(ctx, func(tx *sql.Tx) error {
		model, _, err := excelProbeContext(ctx, tx, id, excelClaimDue)
		if err != nil {
			return err
		}
		claim.Model = model
		err = tx.QueryRowContext(ctx, `UPDATE excel_bps_grants SET version=version+1,claim_until=clock_timestamp()+interval '40 seconds',
			next_probe_at=clock_timestamp()+(SELECT excel_bps_probe_interval(extra) FROM accounts WHERE id=$1),probe_started=false WHERE account_id=$1 RETURNING version`, id).Scan(&claim.Version)
		if err != nil {
			return err
		}
		return excelEvent(ctx, tx, id, "probe_claimed")
	})
	if err != nil {
		return service.ExcelProbeClaim{}, err
	}
	return claim, nil
}

func (r *excelAuthorizationRepository) BeginProbe(ctx context.Context, claim service.ExcelProbeClaim) error {
	return r.transaction(ctx, func(tx *sql.Tx) error {
		_, _, err := excelProbeContext(ctx, tx, claim.AccountID, `c.version=$2 AND c.denied_model=$3 AND c.claim_until>clock_timestamp() AND NOT c.probe_started`, claim.Version, claim.Model)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE excel_bps_grants SET probe_started=true WHERE account_id=$1`, claim.AccountID)
		return err
	})
}

func (r *excelAuthorizationRepository) Recover(ctx context.Context, id, version int64) error {
	return r.transaction(ctx, func(tx *sql.Tx) error {
		_, target, err := excelProbeContext(ctx, tx, id, `c.version=$2 AND c.claim_until>clock_timestamp() AND c.probe_started`, version)
		if err != nil {
			return err
		}
		if target > 0 {
			result, err := tx.ExecContext(ctx, `INSERT INTO account_groups(account_id,group_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, id, target)
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if n > 0 {
				if err := enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountGroupsChanged, &id, nil, buildSchedulerGroupPayload([]int64{target})); err != nil {
					return err
				}
			}
		}
		if _, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=jsonb_set(extra,'{openai_excel_bps}','true'),updated_at=clock_timestamp() WHERE id=$1`, id); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE excel_bps_grants SET state='ready',version=version+1,next_probe_at=NULL,claim_until=NULL,disable_fence=NULL,denied_model=NULL,probe_started=false WHERE account_id=$1`, id); err != nil {
			return err
		}
		if err = excelEvent(ctx, tx, id, "recovered"); err != nil {
			return err
		}
		return enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &id, nil, nil)
	})
}
