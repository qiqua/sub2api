//go:build integration

package repository

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func finishActionSample(t *testing.T, r *scheduledTestPlanRepository, p *service.ScheduledTestPlan, model, verdict string) {
	t.Helper()
	ctx := context.Background()
	run, err := r.ClaimQuality(ctx, p, "manual", time.Now())
	require.NoError(t, err)
	require.NoError(t, r.FinishQuality(ctx, run, service.AccountQualityRound{ResolvedModel: model, Path: "native", Verdict: verdict}))
}

func requireActionHolds(t *testing.T, r *scheduledTestPlanRepository, p *service.ScheduledTestPlan, want ...string) {
	t.Helper()
	holds, err := r.ListQualityHolds(context.Background(), p.ID)
	require.NoError(t, err)
	var got []string
	for _, h := range holds {
		got = append(got, h.Kind+":"+h.Target)
	}
	require.ElementsMatch(t, want, got)
}

func TestQualityActionsThresholdsOwnedRestoreAndDeletion(t *testing.T) {
	ctx := context.Background()
	r, p := newQualityWorkerFixture(t)
	p.Quality.PassThreshold, p.Quality.FailureThreshold = 2, 2
	p, err := r.Update(ctx, p)
	require.NoError(t, err)
	const model = "upstream-a"
	for _, interrupted := range []string{"unknown", "rate_limited", "auth_error"} {
		finishActionSample(t, r, p, model, "fail")
		finishActionSample(t, r, p, model, interrupted)
		requireActionHolds(t, r, p)
	}
	finishActionSample(t, r, p, model, "fail")
	requireActionHolds(t, r, p)
	finishActionSample(t, r, p, model, "fail")
	finishActionSample(t, r, p, model, "fail")
	requireActionHolds(t, r, p, "model:upstream-a")
	require.Error(t, r.Delete(ctx, p.ID))

	peer := *p
	peer.ModelID = "second-alias"
	other, err := r.Create(ctx, &peer)
	require.NoError(t, err)
	finishActionSample(t, r, other, model, "fail")
	finishActionSample(t, r, other, model, "fail")
	finishActionSample(t, r, p, model, "pass")
	requireActionHolds(t, r, p, "model:upstream-a")
	finishActionSample(t, r, p, model, "pass")
	requireActionHolds(t, r, p)
	requireActionHolds(t, r, other, "model:upstream-a")
	require.NoError(t, r.Delete(ctx, p.ID))
	actions, err := r.ListQualityActions(ctx, p.ID, 10)
	require.NoError(t, err)
	require.Len(t, actions, 2)
	require.Equal(t, "apply", actions[1].Operation)
	require.Equal(t, "restore", actions[0].Operation)
	require.Greater(t, actions[0].RunID, actions[1].RunID)
	require.Equal(t, p.AccountID, actions[0].AccountID)

	_, err = r.db.ExecContext(ctx, `UPDATE accounts SET schedulable=false WHERE id=$1`, p.AccountID)
	require.NoError(t, err)
	finishActionSample(t, r, other, model, "pass")
	finishActionSample(t, r, other, model, "pass")
	requireActionHolds(t, r, other, "model:upstream-a")
	require.NoError(t, r.ReleaseQuality(ctx, other.ID, 77))
	requireActionHolds(t, r, other)
	actions, err = r.ListQualityActions(ctx, other.ID, 2)
	require.NoError(t, err)
	require.Len(t, actions, 2)
	require.Equal(t, "restore_conflict", actions[1].Operation)
	require.Equal(t, "account_epoch_changed", actions[1].Reason)
	require.Equal(t, "manual_release", actions[0].Operation)
	require.EqualValues(t, 77, actions[0].ActorID)
	var schedulable bool
	require.NoError(t, r.db.QueryRowContext(ctx, `SELECT schedulable FROM accounts WHERE id=$1`, p.AccountID).Scan(&schedulable))
	require.False(t, schedulable)
}

func TestQualityActionsGroupAndPauseRequireCurrentSelectedModels(t *testing.T) {
	ctx := context.Background()
	for _, action := range []string{"group", "pause"} {
		t.Run(action, func(t *testing.T) {
			r, p := newQualityWorkerFixture(t)
			p.Quality.Action = action
			p.Quality.SelectedModels = []string{"a", "b"}
			wide := "pause:*"
			var groupID int64
			if action == "group" {
				name := fmt.Sprintf("quality-hold-%d", p.ID)
				require.NoError(t, r.db.QueryRowContext(ctx, `INSERT INTO groups (name) VALUES ($1) RETURNING id`, name).Scan(&groupID))
				t.Cleanup(func() { _, _ = r.db.ExecContext(ctx, `DELETE FROM groups WHERE id=$1`, groupID) })
				_, err := r.db.ExecContext(ctx, `INSERT INTO account_groups(account_id,group_id,priority) VALUES ($1,$2,17)`, p.AccountID, groupID)
				require.NoError(t, err)
				p.Quality.GroupIDs = []int64{groupID, groupID + 100000000}
				wide = "group:" + strconv.FormatInt(groupID, 10)
			}
			p, err := r.Update(ctx, p)
			require.NoError(t, err)
			finishActionSample(t, r, p, "a", "fail")
			requireActionHolds(t, r, p, "model:a")
			peer := *p
			peer.ModelID = "alias-b"
			peer.Quality = &service.AccountQualityConfig{Action: "model", QuizVersion: "quiz-v1", FailureThreshold: 2, PassThreshold: 2, AutoRestore: true}
			other, err := r.Create(ctx, &peer)
			require.NoError(t, err)
			finishActionSample(t, r, other, "b", "fail")
			finishActionSample(t, r, other, "b", "fail")
			finishActionSample(t, r, other, "b", "unknown")
			finishActionSample(t, r, p, "a", "fail")
			requireActionHolds(t, r, p, "model:a")
			finishActionSample(t, r, other, "b", "fail")
			finishActionSample(t, r, p, "a", "fail")
			requireActionHolds(t, r, p, "model:a")
			finishActionSample(t, r, other, "b", "fail")
			abandoned, err := r.ClaimQuality(ctx, other, "manual", time.Now())
			require.NoError(t, err)
			_, err = r.db.ExecContext(ctx, `UPDATE account_quality_runs SET lease_until=now()-interval '1 second' WHERE id=$1`, abandoned.ID)
			require.NoError(t, err)
			finishActionSample(t, r, p, "a", "fail")
			requireActionHolds(t, r, p, "model:a")
			finishActionSample(t, r, other, "b", "fail")
			finishActionSample(t, r, other, "b", "fail")
			finishActionSample(t, r, p, "a", "fail")
			requireActionHolds(t, r, p, "model:a", wide)
			var schedulable bool
			require.NoError(t, r.db.QueryRowContext(ctx, `SELECT schedulable FROM accounts WHERE id=$1`, p.AccountID).Scan(&schedulable))
			require.Equal(t, action != "pause", schedulable)
			if action == "group" {
				var membership bool
				require.NoError(t, r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM account_groups WHERE account_id=$1 AND group_id=$2)`, p.AccountID, groupID).Scan(&membership))
				require.False(t, membership)
			}
			finishActionSample(t, r, p, "a", "pass")
			requireActionHolds(t, r, p, wide)
			finishActionSample(t, r, other, "b", "pass")
			finishActionSample(t, r, p, "a", "pass")
			requireActionHolds(t, r, p, wide)
			finishActionSample(t, r, other, "b", "pass")
			finishActionSample(t, r, p, "a", "pass")
			requireActionHolds(t, r, p)
			require.NoError(t, r.db.QueryRowContext(ctx, `SELECT schedulable FROM accounts WHERE id=$1`, p.AccountID).Scan(&schedulable))
			require.True(t, schedulable)
			if action == "group" {
				var priority int
				require.NoError(t, r.db.QueryRowContext(ctx, `SELECT priority FROM account_groups WHERE account_id=$1 AND group_id=$2`, p.AccountID, groupID).Scan(&priority))
				require.Equal(t, 17, priority)
			}
		})
	}
}

func TestQualityActionsObservationAndAuditProjection(t *testing.T) {
	ctx := context.Background()
	r, p := newQualityWorkerFixture(t)
	p.Quality.Action = "observe"
	p, err := r.Update(ctx, p)
	require.NoError(t, err)
	finishActionSample(t, r, p, "a", "fail")
	requireActionHolds(t, r, p)
	actions, err := r.ListQualityActions(ctx, p.ID, 1)
	require.NoError(t, err)
	require.Len(t, actions, 1)
	require.Equal(t, "observe", actions[0].Operation)
	var events int
	require.NoError(t, r.db.QueryRowContext(ctx, `SELECT count(*) FROM scheduler_outbox WHERE account_id=$1`, p.AccountID).Scan(&events))
	require.Zero(t, events)

	tx, err := r.db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	shared := AccountActionRecord{Source: "bps", AccountID: p.AccountID, OwnerID: p.ID, Kind: "bps", Operation: "restore_conflict",
		Details: map[string]any{"conflict_fields": []string{"openai_excel_bps_models", "private-field"}}}
	require.NoError(t, RecordAccountActionTx(ctx, tx, shared, false))
	shared.Source = "oauth_429"
	require.NoError(t, RecordAccountActionTx(ctx, tx, shared, false))
	require.NoError(t, tx.Commit())
	actions, err = r.ListQualityActions(ctx, p.ID, 10)
	require.NoError(t, err)
	require.Len(t, actions, 2)
	require.Equal(t, "bps", actions[0].Source)
	require.Equal(t, []string{"openai_excel_bps_models"}, actions[0].ConflictFields)
	require.Equal(t, "quality", actions[1].Source)
}

func TestQualityActionsOutboxFailureRollsBackHoldAndAudit(t *testing.T) {
	ctx := context.Background()
	r, p := newQualityWorkerFixture(t)
	tx, err := r.db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	locked, epoch, err := lockQualityPlan(ctx, tx, p.ID)
	require.NoError(t, err)
	// Only this connection sees the failing outbox. Exercise the production
	// insert (including deduplication) without changing any shared table.
	_, err = tx.ExecContext(ctx, `CREATE TEMP TABLE scheduler_outbox (LIKE public.scheduler_outbox INCLUDING ALL) ON COMMIT DROP;
		ALTER TABLE pg_temp.scheduler_outbox ADD CHECK (false)`)
	require.NoError(t, err)
	err = applyQualityRoundTx(ctx, tx, locked, 10, service.AccountQualityRound{ResolvedModel: "a", Path: "native", Verdict: "fail"}, epoch, 1, 0)
	require.ErrorContains(t, err, "check constraint")
	require.NoError(t, tx.Rollback())
	requireActionHolds(t, r, p)
	actions, err := r.ListQualityActions(ctx, p.ID, 10)
	require.NoError(t, err)
	require.Empty(t, actions)
}

func TestQualityActionsAutoRestoreOffAndRuleConflict(t *testing.T) {
	ctx := context.Background()
	r, p := newQualityWorkerFixture(t)
	p.Quality.AutoRestore = false
	p, err := r.Update(ctx, p)
	require.NoError(t, err)
	finishActionSample(t, r, p, "a", "fail")
	finishActionSample(t, r, p, "a", "pass")
	requireActionHolds(t, r, p, "model:a")
	actions, err := r.ListQualityActions(ctx, p.ID, 10)
	require.NoError(t, err)
	require.Len(t, actions, 1)
	p.Quality.AutoRestore = true
	p, err = r.Update(ctx, p)
	require.NoError(t, err)
	finishActionSample(t, r, p, "a", "pass")
	requireActionHolds(t, r, p, "model:a")
	actions, err = r.ListQualityActions(ctx, p.ID, 1)
	require.NoError(t, err)
	require.Len(t, actions, 1)
	require.Equal(t, "plan_epoch_changed", actions[0].Reason)
}
