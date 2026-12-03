package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// A snapshot authorizes exactly one inverse write. Overlapping rules keep
// independent copies. A preexisting pause or legacy overlay has no inverse.
type qualityPhysicalSnapshot struct {
	priority  *int
	createdAt *time.Time
	resume    bool
}

func (s qualityPhysicalSnapshot) ownsChange() bool { return s.priority != nil || s.resume }

type qualityBindingState struct {
	Member    bool       `json:"member"`
	Priority  *int       `json:"priority,omitempty"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

func (s qualityPhysicalSnapshot) bindingState() qualityBindingState {
	return qualityBindingState{Member: s.priority != nil, Priority: s.priority, CreatedAt: s.createdAt}
}

type qualityScheduleState struct {
	Schedulable bool `json:"schedulable"`
}

func qualityTargetState(ctx context.Context, tx *sql.Tx, a AccountActionRecord) (any, error) {
	if a.Kind == "pause" {
		var s qualityScheduleState
		err := tx.QueryRowContext(ctx, `SELECT schedulable FROM accounts WHERE id=$1`, a.AccountID).Scan(&s.Schedulable)
		return s, err
	}
	var s qualityPhysicalSnapshot
	err := tx.QueryRowContext(ctx, `SELECT priority,created_at FROM account_groups WHERE account_id=$1 AND group_id=$2`, a.AccountID, a.Target).Scan(&s.priority, &s.createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return s.bindingState(), err
}

func applyQualityPhysicalTarget(ctx context.Context, tx *sql.Tx, a AccountActionRecord, round service.AccountQualityRound) error {
	var owned bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM account_quality_holds WHERE account_id=$1 AND plan_id=$2 AND kind=$3 AND target=$4)`, a.AccountID, a.OwnerID, a.Kind, a.Target).Scan(&owned); err != nil || owned {
		return err
	}

	// The account lock serializes ownership claims. An existing physical hold
	// stays effective until its last owner releases it. Only current provenance
	// can be shared; a stale hold cannot grant a new rule a right to restore.
	var snapshot qualityPhysicalSnapshot
	var epoch int64
	var currentRule bool
	err := tx.QueryRowContext(ctx, `SELECT h.binding_priority,h.binding_created_at,h.resume_schedulable,h.account_epoch,p.quality_epoch=h.plan_epoch
		FROM account_quality_holds h JOIN scheduled_test_plans p ON p.id=h.plan_id
		WHERE h.account_id=$1 AND h.kind=$2 AND h.target=$3 AND (h.binding_priority IS NOT NULL OR h.resume_schedulable)
		ORDER BY (h.account_epoch=$4 AND p.quality_epoch=h.plan_epoch) DESC,h.plan_id LIMIT 1`, a.AccountID, a.Kind, a.Target, a.AccountEpoch).Scan(&snapshot.priority, &snapshot.createdAt, &snapshot.resume, &epoch, &currentRule)
	switch {
	case err == nil:
		if epoch != a.AccountEpoch || !currentRule {
			snapshot = qualityPhysicalSnapshot{}
		}
		a.Before, err = qualityTargetState(ctx, tx, a)
		a.After = a.Before
	case !errors.Is(err, sql.ErrNoRows):
		return err
	case a.Kind == "group":
		err = tx.QueryRowContext(ctx, `SELECT priority,created_at FROM quality_remove_binding($1,$2)`, a.AccountID, a.Target).Scan(&snapshot.priority, &snapshot.createdAt)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		a.Before, a.After = snapshot.bindingState(), qualityBindingState{}
	case a.Kind == "pause":
		var scheduled bool
		err = tx.QueryRowContext(ctx, `SELECT * FROM quality_set_schedulable($1,false)`, a.AccountID).Scan(&scheduled)
		snapshot.resume = err == nil
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
		a.Before, a.After = qualityScheduleState{snapshot.resume}, qualityScheduleState{scheduled}
	}
	if err != nil {
		return err
	}
	added, err := insertQualityHold(ctx, tx, a, round, snapshot)
	if err != nil {
		return err
	}
	if !added {
		return errors.New("quality target claimed under account lock")
	}
	a.Operation = "apply"
	return recordQualityWideAction(ctx, tx, a)
}

// restorePhysicalTarget never changes another owner's row. If an independent
// owner remains, its snapshot persists. The last owner uses a guarded insert
// or update so a changed binding (including its priority) always wins.
func restorePhysicalTarget(ctx context.Context, tx *sql.Tx, a *AccountActionRecord, s qualityPhysicalSnapshot) (string, error) {
	if !s.ownsChange() {
		return "", nil
	}
	var held bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM account_quality_holds WHERE account_id=$1 AND plan_id<>$2 AND kind=$3 AND target=$4 AND (binding_priority IS NOT NULL OR resume_schedulable))`, a.AccountID, a.OwnerID, a.Kind, a.Target).Scan(&held); err != nil || held {
		return "", err
	}
	if a.Kind == "pause" {
		var scheduled bool
		err := tx.QueryRowContext(ctx, `SELECT * FROM quality_set_schedulable($1,true)`, a.AccountID).Scan(&scheduled)
		if errors.Is(err, sql.ErrNoRows) {
			return "schedulable_changed", nil
		}
		if err == nil {
			a.After = qualityScheduleState{scheduled}
		}
		return "", err
	}
	var priority int
	err := tx.QueryRowContext(ctx, `SELECT * FROM quality_restore_binding($1,$2,$3,$4)`, a.AccountID, a.Target, *s.priority, *s.createdAt).Scan(&priority)
	if errors.Is(err, sql.ErrNoRows) {
		return "membership_changed", nil
	}
	if err == nil {
		a.After = s.bindingState()
	}
	return "", err
}

func recordQualityWideAction(ctx context.Context, tx *sql.Tx, a AccountActionRecord) error {
	if err := RecordAccountActionTx(ctx, tx, a, true); err != nil {
		return err
	}
	if a.Kind != "group" {
		return nil
	}
	gid, err := strconv.ParseInt(a.Target, 10, 64)
	if err != nil {
		return fmt.Errorf("invalid quality group target: %w", err)
	}
	// The account refresh discovers its current groups. Refresh the removed
	// bucket explicitly, including the old ungrouped bucket on reattachment.
	if err := enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountGroupsChanged, &a.AccountID, nil, buildSchedulerGroupPayload([]int64{gid})); err != nil {
		return err
	}
	before, bok := a.Before.(qualityBindingState)
	after, aok := a.After.(qualityBindingState)
	if bok && aok && !before.Member && after.Member {
		return enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountGroupsChanged, &a.AccountID, nil, buildSchedulerGroupPayload([]int64{0}))
	}
	return nil
}
