package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// AccountActionRecord identifies the rule and the specific change it owns. Before,
// After and Details contain only the affected, non-secret fields. IDs without a
// corresponding run, rule or human actor may be zero.
type AccountActionRecord struct {
	Source       string
	OwnerID      int64
	AccountID    int64
	RunID        int64
	ActorID      int64
	Kind         string
	Target       string
	Operation    string
	Reason       string
	RuleEpoch    int64
	AccountEpoch int64
	Before       any
	After        any
	Details      any
}

// RecordAccountActionTx appends the audit and, for a scheduling change, queues a
// snapshot refresh. Callers must roll back their mutation on any error.
func RecordAccountActionTx(ctx context.Context, tx *sql.Tx, action AccountActionRecord, schedulerChanged bool) error {
	before, err := json.Marshal(action.Before)
	if err != nil {
		return fmt.Errorf("encode action before state: %w", err)
	}
	after, err := json.Marshal(action.After)
	if err != nil {
		return fmt.Errorf("encode action after state: %w", err)
	}
	details, err := json.Marshal(action.Details)
	if err != nil {
		return fmt.Errorf("encode action details: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO account_action_audit
		(source, owner_id, account_id, run_id, actor_id, kind, target, operation, reason,
		 rule_epoch, account_epoch, before_state, after_state, details)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		action.Source, action.OwnerID, action.AccountID, action.RunID, action.ActorID,
		action.Kind, action.Target, action.Operation, action.Reason, action.RuleEpoch,
		action.AccountEpoch, before, after, details)
	if err != nil {
		return fmt.Errorf("record %s account action: %w", action.Source, err)
	}
	if schedulerChanged {
		return enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &action.AccountID, nil, nil)
	}
	return nil
}

func (r *scheduledTestPlanRepository) ListQualityActions(ctx context.Context, planID int64, limit int) ([]service.AccountQualityAction, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id, owner_id, run_id, account_id, actor_id, kind, target, operation, reason, created_at, source,
		ARRAY(SELECT field FROM unnest(ARRAY['openai_excel_bps','openai_excel_bps_all_models','openai_excel_bps_models']) AS f(field)
			WHERE source='bps' AND jsonb_typeof(details->'conflict_fields')='array' AND (details->'conflict_fields') ? field)
		FROM account_action_audit WHERE source IN ('quality','bps') AND owner_id=$1 ORDER BY id DESC LIMIT $2`, planID, min(limit, 1000))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	actions := make([]service.AccountQualityAction, 0)
	for rows.Next() {
		var a service.AccountQualityAction
		if err := rows.Scan(&a.ID, &a.PlanID, &a.RunID, &a.AccountID, &a.ActorID, &a.Kind, &a.Target, &a.Operation, &a.Reason, &a.CreatedAt, &a.Source, pq.Array(&a.ConflictFields)); err != nil {
			return nil, err
		}
		actions = append(actions, a)
	}
	return actions, rows.Err()
}
