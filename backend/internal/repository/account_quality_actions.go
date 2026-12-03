package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// The caller holds the account and plan row locks, has fenced the run, and has
// already persisted this round's evidence and streaks in tx.
func applyQualityRoundTx(ctx context.Context, tx *sql.Tx, plan *service.ScheduledTestPlan, runID int64, round service.AccountQualityRound, accountEpoch int64, fails, passes int) error {
	cfg := plan.Quality
	if cfg == nil || !plan.Enabled || round.ResolvedModel == "" {
		return nil
	}
	action := AccountActionRecord{Source: "quality", OwnerID: plan.ID, AccountID: plan.AccountID, RunID: runID,
		RuleEpoch: plan.QualityEpoch, AccountEpoch: accountEpoch}
	switch round.Verdict {
	case "pass":
		if !cfg.AutoRestore || cfg.PassThreshold <= 0 || passes < cfg.PassThreshold {
			return nil
		}
		return restoreQualityHolds(ctx, tx, plan, action, &round)
	case "fail":
		if cfg.FailureThreshold <= 0 || fails < cfg.FailureThreshold {
			return nil
		}
	default:
		return nil
	}
	action.Kind, action.Target = cfg.Action, round.ResolvedModel
	action.Reason = "failure_threshold"
	action.Details = map[string]any{"model": round.ResolvedModel, "path": round.Path, "quiz_version": cfg.QuizVersion, "failure_streak": fails}
	switch cfg.Action {
	case "observe":
		action.Operation = "observe"
		return RecordAccountActionTx(ctx, tx, action, false)
	case "model", "group", "pause":
		action.Kind = "model"
		if err := addQualityHold(ctx, tx, action, round); err != nil || cfg.Action == "model" {
			return err
		}
		return applyWideQualityHold(ctx, tx, action, round, cfg)
	default:
		return fmt.Errorf("unknown account quality action %q", cfg.Action)
	}
}

func insertQualityHold(ctx context.Context, tx *sql.Tx, action AccountActionRecord, round service.AccountQualityRound, snapshot qualityPhysicalSnapshot) (bool, error) {
	result, err := tx.ExecContext(ctx, `INSERT INTO account_quality_holds
		(account_id, plan_id, kind, target, plan_epoch, account_epoch, run_id, model, path, binding_priority,binding_created_at,resume_schedulable)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) ON CONFLICT (account_id,plan_id,kind,target) DO NOTHING`,
		action.AccountID, action.OwnerID, action.Kind, action.Target, action.RuleEpoch, action.AccountEpoch, action.RunID, round.ResolvedModel, round.Path,
		snapshot.priority, snapshot.createdAt, snapshot.resume)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func addQualityHold(ctx context.Context, tx *sql.Tx, action AccountActionRecord, round service.AccountQualityRound) error {
	added, err := insertQualityHold(ctx, tx, action, round, qualityPhysicalSnapshot{})
	if err != nil || !added {
		return err
	}
	action.Operation, action.Before, action.After = "apply", false, true
	return RecordAccountActionTx(ctx, tx, action, true)
}

// Every selected final model needs a live plan. If two enabled plans have
// sampled the same target, both must agree. A stale hold cannot stand in for
// a new failure streak or be adopted by a reconfigured plan.
func selectedQualityModelsReady(ctx context.Context, tx *sql.Tx, accountID, accountEpoch int64, models []string, restoring bool) (bool, error) {
	if len(models) == 0 {
		return false, nil
	}
	var ready bool
	err := tx.QueryRowContext(ctx, `SELECT NOT EXISTS (
		SELECT s.model FROM unnest($3::text[]) AS s(model)
		LEFT JOIN scheduled_test_plans p ON p.account_id=$1 AND p.enabled AND p.quality_config IS NOT NULL
			AND p.quality_config->>'action' <> $5
			AND (p.quality_evidence_model=s.model OR (NULLIF(p.quality_evidence_model,'') IS NULL AND p.model_id=s.model))
		LEFT JOIN account_quality_holds h ON h.account_id=p.account_id AND h.plan_id=p.id AND h.kind='model'
			AND h.target=s.model AND h.plan_epoch=p.quality_epoch AND h.account_epoch=$2
		GROUP BY s.model HAVING NOT bool_and(COALESCE(
			p.quality_evidence_model=s.model AND p.quality_evidence_account_epoch=$2 AND
			NOT EXISTS (SELECT 1 FROM account_quality_runs r WHERE r.plan_id=p.id AND r.finished_at IS NULL AND r.lease_until<=clock_timestamp()) AND
			CASE WHEN $4 THEN p.quality_passes >= GREATEST(1,(p.quality_config->>'pass_threshold')::int) AND p.quality_failures=0
			ELSE h.plan_id IS NOT NULL AND p.quality_failures >= GREATEST(1,(p.quality_config->>'failure_threshold')::int) AND p.quality_passes=0 END,
			false))
	)`, accountID, accountEpoch, pq.Array(models), restoring, service.QualityActionEnableBPS).Scan(&ready)
	return ready, err
}

func applyWideQualityHold(ctx context.Context, tx *sql.Tx, action AccountActionRecord, round service.AccountQualityRound, cfg *service.AccountQualityConfig) error {
	ready, err := selectedQualityModelsReady(ctx, tx, action.AccountID, action.AccountEpoch, cfg.SelectedModels, false)
	if err != nil || !ready {
		return err
	}
	action.Reason = "all_selected_models_isolated"
	if cfg.Action == "pause" {
		action.Kind, action.Target = "pause", "*"
		return applyQualityPhysicalTarget(ctx, tx, action, round)
	}
	action.Kind = "group"
	for _, id := range cfg.GroupIDs {
		action.Target = strconv.FormatInt(id, 10)
		if err := applyQualityPhysicalTarget(ctx, tx, action, round); err != nil {
			return err
		}
	}
	return nil
}
