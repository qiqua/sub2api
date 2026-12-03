package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type ownedQualityHold struct {
	kind         string
	target       string
	model        string
	path         string
	planEpoch    int64
	accountEpoch int64
	runID        int64
	snapshot     qualityPhysicalSnapshot
}

func listOwnedQualityHolds(ctx context.Context, tx *sql.Tx, accountID, planID int64) ([]ownedQualityHold, error) {
	rows, err := tx.QueryContext(ctx, `SELECT kind, target, model, path, plan_epoch, account_epoch, run_id,binding_priority,binding_created_at,resume_schedulable
		FROM account_quality_holds WHERE account_id=$1 AND plan_id=$2 ORDER BY kind,target`, accountID, planID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var holds []ownedQualityHold
	for rows.Next() {
		var h ownedQualityHold
		if err := rows.Scan(&h.kind, &h.target, &h.model, &h.path, &h.planEpoch, &h.accountEpoch, &h.runID, &h.snapshot.priority, &h.snapshot.createdAt, &h.snapshot.resume); err != nil {
			return nil, err
		}
		holds = append(holds, h)
	}
	return holds, rows.Err()
}

// An administrator can explicitly relinquish this plan's overlays even after a
// configuration change. The caller fences old runs in the same transaction.
func releaseQualityTx(ctx context.Context, tx *sql.Tx, plan *service.ScheduledTestPlan, actorID int64) error {
	action := AccountActionRecord{Source: "quality", OwnerID: plan.ID, AccountID: plan.AccountID, ActorID: actorID, RuleEpoch: plan.QualityEpoch}
	if err := tx.QueryRowContext(ctx, `SELECT quality_config_epoch FROM accounts WHERE id=$1`, plan.AccountID).Scan(&action.AccountEpoch); err != nil {
		return err
	}
	return restoreQualityHolds(ctx, tx, plan, action, nil)
}

func (h ownedQualityHold) restoreConflict(action AccountActionRecord, round *service.AccountQualityRound) string {
	switch {
	case action.RuleEpoch != h.planEpoch:
		return "plan_epoch_changed"
	case action.AccountEpoch != h.accountEpoch:
		return "account_epoch_changed"
	case round != nil && round.ResolvedModel != h.model:
		return "resolved_model_changed"
	case round != nil && round.Path != h.path:
		return "probe_path_changed"
	default:
		return ""
	}
}

func restoreQualityHolds(ctx context.Context, tx *sql.Tx, plan *service.ScheduledTestPlan, base AccountActionRecord, round *service.AccountQualityRound) error {
	holds, err := listOwnedQualityHolds(ctx, tx, base.AccountID, base.OwnerID)
	if err != nil {
		return err
	}
	var groupsChecked, groupsReady bool
	for _, hold := range holds {
		action := base
		action.Kind, action.Target = hold.kind, hold.target
		action.Before, action.After = true, false
		action.Operation, action.Reason = "manual_release", "administrator_release"
		action.Details = map[string]any{"hold_run_id": hold.runID, "hold_model": hold.model, "hold_path": hold.path,
			"hold_plan_epoch": hold.planEpoch, "hold_account_epoch": hold.accountEpoch}
		wide := hold.kind == "group" || hold.kind == "pause"
		if wide {
			action.Before, err = qualityTargetState(ctx, tx, action)
			if err != nil {
				return err
			}
			action.After = action.Before
		}
		// Explicit release relinquishes stale ownership, but cannot replay a
		// stale inverse write. Keep the administrator's current physical value.
		var conflict string
		if round != nil || hold.snapshot.ownsChange() {
			conflict = hold.restoreConflict(base, round)
		}
		if round != nil && conflict == "" {
			action.Operation, action.Reason = "restore", "pass_threshold"
			if wide {
				if !groupsChecked {
					groupsReady, err = selectedQualityModelsReady(ctx, tx, base.AccountID, base.AccountEpoch, plan.Quality.SelectedModels, true)
					if err != nil {
						return err
					}
					groupsChecked = true
				}
				if !groupsReady {
					continue
				}
				action.Reason = "all_selected_models_passed"
			}
		}
		if wide && conflict == "" {
			conflict, err = restorePhysicalTarget(ctx, tx, &action, hold.snapshot)
			if err != nil {
				return err
			}
		}
		if conflict != "" {
			action.Operation, action.Reason = "restore_conflict", conflict
			action.After = action.Before
			if round != nil {
				if err := RecordAccountActionTx(ctx, tx, action, false); err != nil {
					return err
				}
				continue
			}
		}
		result, err := tx.ExecContext(ctx, `DELETE FROM account_quality_holds WHERE account_id=$1 AND plan_id=$2 AND kind=$3 AND target=$4`, base.AccountID, base.OwnerID, hold.kind, hold.target)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return errors.New("quality hold disappeared under account lock")
		}
		if wide {
			err = recordQualityWideAction(ctx, tx, action)
		} else {
			err = RecordAccountActionTx(ctx, tx, action, true)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
