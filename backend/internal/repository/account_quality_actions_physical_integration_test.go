//go:build integration

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func qualityTestBinding(t *testing.T, r *scheduledTestPlanRepository, accountID int64, priority int) int64 {
	t.Helper()
	var id int64
	require.NoError(t, r.db.QueryRow(`INSERT INTO groups(name) VALUES($1) RETURNING id`, fmt.Sprintf("quality-binding-%d-%d", accountID, priority)).Scan(&id))
	t.Cleanup(func() { _, _ = r.db.Exec(`DELETE FROM groups WHERE id=$1`, id) })
	_, err := r.db.Exec(`INSERT INTO account_groups(account_id,group_id,priority,created_at) VALUES($1,$2,$3,'2020-01-02 03:04:05+00')`, accountID, id, priority)
	require.NoError(t, err)
	return id
}

func requireQualityBinding(t *testing.T, r *scheduledTestPlanRepository, accountID, id int64, want int) {
	t.Helper()
	var priority int
	err := r.db.QueryRow(`SELECT priority FROM account_groups WHERE account_id=$1 AND group_id=$2`, accountID, id).Scan(&priority)
	if want < 0 {
		require.ErrorIs(t, err, sql.ErrNoRows)
		return
	}
	require.NoError(t, err)
	require.Equal(t, want, priority)
}

func requireQualitySchedule(t *testing.T, r *scheduledTestPlanRepository, id int64, want bool) {
	t.Helper()
	var enabled bool
	require.NoError(t, r.db.QueryRow(`SELECT schedulable FROM accounts WHERE id=$1`, id).Scan(&enabled))
	require.Equal(t, want, enabled)
}

func TestQualityActionsPhysicalOverlap(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []string{"group", "pause"} {
		t.Run(kind, func(t *testing.T) {
			r, p := newQualityWorkerFixture(t)
			g := qualityTestBinding(t, r, p.AccountID, 27)
			keep := qualityTestBinding(t, r, p.AccountID, 62)
			p.Quality.Action = kind
			p.Quality.SelectedModels = []string{"a"}
			if kind == "group" {
				p.Quality.GroupIDs = []int64{g}
			}
			p, err := r.Update(ctx, p)
			require.NoError(t, err)
			peer := *p
			qcfg := *p.Quality
			qcfg.SelectedModels = []string{"b"}
			peer.Quality = &qcfg
			peer.ModelID = "b"
			q, err := r.Create(ctx, &peer)
			require.NoError(t, err)
			var epoch int64
			require.NoError(t, r.db.QueryRow(`SELECT quality_config_epoch FROM accounts WHERE id=$1`, p.AccountID).Scan(&epoch))
			finishActionSample(t, r, p, "a", "fail")
			finishActionSample(t, r, q, "b", "fail")
			wide := "pause:*"
			if kind == "group" {
				wide = "group:" + strconv.FormatInt(g, 10)
			}
			requireActionHolds(t, r, p, "model:a", wide)
			requireActionHolds(t, r, q, "model:b", wide)
			finishActionSample(t, r, p, "a", "pass")
			requireActionHolds(t, r, p)
			requireActionHolds(t, r, q, "model:b", wide)
			requireQualitySchedule(t, r, p.AccountID, kind != "pause")
			if kind == "group" {
				requireQualityBinding(t, r, p.AccountID, g, -1)
			}
			finishActionSample(t, r, q, "b", "pass")
			requireActionHolds(t, r, q)
			requireQualitySchedule(t, r, p.AccountID, true)
			requireQualityBinding(t, r, p.AccountID, g, 27)
			requireQualityBinding(t, r, p.AccountID, keep, 62)
			var epochAfter int64
			require.NoError(t, r.db.QueryRow(`SELECT quality_config_epoch FROM accounts WHERE id=$1`, p.AccountID).Scan(&epochAfter))
			require.Equal(t, epoch, epochAfter)
			var before, after string
			if kind == "group" {
				require.NoError(t, r.db.QueryRow(`SELECT (before_state-'created_at')::text,after_state::text FROM account_action_audit WHERE owner_id=$1 AND kind='group' AND operation='apply'`, p.ID).Scan(&before, &after))
				require.JSONEq(t, `{"member":true,"priority":27}`, before)
				require.JSONEq(t, `{"member":false}`, after)
				var exact bool
				require.NoError(t, r.db.QueryRow(`SELECT created_at='2020-01-02 03:04:05+00' FROM account_groups WHERE account_id=$1 AND group_id=$2`, p.AccountID, g).Scan(&exact))
				require.True(t, exact)
			} else {
				require.NoError(t, r.db.QueryRow(`SELECT before_state::text,after_state::text FROM account_action_audit WHERE owner_id=$1 AND kind='pause' AND operation='apply'`, p.ID).Scan(&before, &after))
				require.JSONEq(t, `{"schedulable":true}`, before)
				require.JSONEq(t, `{"schedulable":false}`, after)
			}
		})
	}
}

func TestQualityActionsPhysicalRestoreManualEdits(t *testing.T) {
	ctx := context.Background()
	for _, edit := range []string{"rebind", "priority", "confirm_pause", "previous_pause", "deleted_group"} {
		t.Run(edit, func(t *testing.T) {
			r, p := newQualityWorkerFixture(t)
			g := qualityTestBinding(t, r, p.AccountID, 13)
			keep := qualityTestBinding(t, r, p.AccountID, 51)
			p.Quality.Action = "group"
			p.Quality.SelectedModels = []string{"a"}
			p.Quality.GroupIDs = []int64{g}
			if edit == "confirm_pause" || edit == "previous_pause" {
				p.Quality.Action = "pause"
				p.Quality.GroupIDs = nil
			}
			if edit == "previous_pause" {
				_, err := r.db.Exec(`UPDATE accounts SET schedulable=false WHERE id=$1`, p.AccountID)
				require.NoError(t, err)
			}
			p, err := r.Update(ctx, p)
			require.NoError(t, err)
			finishActionSample(t, r, p, "a", "fail")
			switch edit {
			case "rebind":
				_, err = r.db.Exec(`INSERT INTO account_groups(account_id,group_id,priority) VALUES($1,$2,94)`, p.AccountID, g)
			case "priority":
				_, err = r.db.Exec(`UPDATE account_groups SET priority=94 WHERE account_id=$1 AND group_id=$2`, p.AccountID, keep)
			case "confirm_pause":
				_, err = r.db.Exec(`UPDATE accounts SET schedulable=false WHERE id=$1`, p.AccountID)
			case "deleted_group":
				_, err = r.db.Exec(`UPDATE groups SET deleted_at=now() WHERE id=$1`, g)
			}
			require.NoError(t, err)
			finishActionSample(t, r, p, "a", "pass")
			if edit != "previous_pause" {
				var reason string
				require.NoError(t, r.db.QueryRow(`SELECT reason FROM account_action_audit WHERE owner_id=$1 AND kind=$2 AND operation='restore_conflict'`, p.ID, p.Quality.Action).Scan(&reason))
				if edit == "deleted_group" {
					require.Equal(t, "membership_changed", reason)
				} else {
					require.Equal(t, "account_epoch_changed", reason)
				}
			}
			require.NoError(t, r.ReleaseQuality(ctx, p.ID, 21))
			requireActionHolds(t, r, p)
			switch edit {
			case "rebind":
				requireQualityBinding(t, r, p.AccountID, g, 94)
			case "priority":
				requireQualityBinding(t, r, p.AccountID, g, -1)
				requireQualityBinding(t, r, p.AccountID, keep, 94)
			case "deleted_group":
				requireQualityBinding(t, r, p.AccountID, g, -1)
			default:
				requireQualitySchedule(t, r, p.AccountID, false)
			}
		})
	}
}

// Force the second group's refresh to fail on one dedicated connection after
// the first binding, hold and audit have been written. Exercise FinishQuality,
// including its evidence, lease and commit boundary, in both directions.
func TestQualityActionsPhysicalPartialRollback(t *testing.T) {
	ctx := context.Background()
	for _, restoring := range []bool{false, true} {
		t.Run(fmt.Sprintf("restore_%t", restoring), func(t *testing.T) {
			r, p := newQualityWorkerFixture(t)
			g1 := qualityTestBinding(t, r, p.AccountID, 8)
			g2 := qualityTestBinding(t, r, p.AccountID, 39)
			// Hold enumeration sorts target text. Put the failure last in both paths.
			if strconv.FormatInt(g1, 10) > strconv.FormatInt(g2, 10) {
				g1, g2 = g2, g1
			}
			p.Quality.Action = "group"
			p.Quality.SelectedModels = []string{"a"}
			p.Quality.GroupIDs = []int64{g1, g2}
			p, err := r.Update(ctx, p)
			require.NoError(t, err)
			verdict := "fail"
			if restoring {
				finishActionSample(t, r, p, "a", "fail")
				verdict = "pass"
			}
			run, err := r.ClaimQuality(ctx, p, "manual", time.Now())
			require.NoError(t, err)
			private, err := sql.Open("postgres", integrationDSN)
			require.NoError(t, err)
			t.Cleanup(func() { _ = private.Close() })
			private.SetMaxOpenConns(1)
			_, err = private.Exec(fmt.Sprintf(`CREATE TEMP TABLE scheduler_outbox (LIKE public.scheduler_outbox INCLUDING ALL); ALTER TABLE pg_temp.scheduler_outbox ADD CHECK (NOT (payload @> '{"group_ids":[%d]}'::jsonb))`, g2))
			require.NoError(t, err)
			isolated := &scheduledTestPlanRepository{db: private}
			err = isolated.FinishQuality(ctx, run, service.AccountQualityRound{ResolvedModel: "a", Path: "native", Verdict: verdict})
			require.ErrorContains(t, err, "check constraint")
			var n int
			require.NoError(t, private.QueryRow(`SELECT count(*) FROM pg_temp.scheduler_outbox`).Scan(&n))
			require.Zero(t, n)
			require.NoError(t, r.db.QueryRow(`SELECT count(*) FROM account_action_audit WHERE run_id=$1 AND owner_id=$2`, run.ID, p.ID).Scan(&n))
			require.Zero(t, n)
			var running bool
			require.NoError(t, r.db.QueryRow(`SELECT finished_at IS NULL AND verdict='running' FROM account_quality_runs WHERE id=$1`, run.ID).Scan(&running))
			require.True(t, running)
			var passes, fails int
			require.NoError(t, r.db.QueryRow(`SELECT quality_passes,quality_failures FROM scheduled_test_plans WHERE id=$1`, p.ID).Scan(&passes, &fails))
			require.Zero(t, passes)
			if restoring {
				require.Equal(t, 1, fails)
				requireActionHolds(t, r, p, "model:a", fmt.Sprintf("group:%d", g1), fmt.Sprintf("group:%d", g2))
				requireQualityBinding(t, r, p.AccountID, g1, -1)
				requireQualityBinding(t, r, p.AccountID, g2, -1)
			} else {
				require.Zero(t, fails)
				requireActionHolds(t, r, p)
				require.NoError(t, r.db.QueryRow(`SELECT count(*) FROM account_groups WHERE account_id=$1 AND ((group_id=LEAST($2::bigint,$3::bigint) AND priority=8) OR (group_id=GREATEST($2::bigint,$3::bigint) AND priority=39))`, p.AccountID, g1, g2).Scan(&n))
				require.Equal(t, 2, n)
			}
			// The original lease still owns the retry after a transaction failure.
			require.NoError(t, r.FinishQuality(ctx, run, service.AccountQualityRound{ResolvedModel: "a", Path: "native", Verdict: verdict}))
		})
	}
}

func TestQualityActionsReleaseLegacyOverlays(t *testing.T) {
	ctx := context.Background()
	r, p := newQualityWorkerFixture(t)
	groupID := qualityTestBinding(t, r, p.AccountID, 29)
	_, err := r.db.Exec(`UPDATE accounts SET schedulable=false WHERE id=$1`, p.AccountID)
	require.NoError(t, err)
	// Migration 255 writers omit every physical snapshot column. An absent
	// target supplies no evidence that a legacy rule actually removed it.
	_, err = r.db.Exec(`INSERT INTO account_quality_holds(account_id,plan_id,kind,target,plan_epoch,account_epoch,run_id,model,path)
		SELECT a.id,$2,t.kind,t.target,$3,a.quality_config_epoch,4,'a','native' FROM accounts a CROSS JOIN
		(VALUES ('pause','*'),('group',$4::text),('group',$5::text)) t(kind,target) WHERE a.id=$1`, p.AccountID, p.ID, p.QualityEpoch, strconv.FormatInt(groupID, 10), strconv.FormatInt(groupID+1000000, 10))
	require.NoError(t, err)
	require.NoError(t, r.ReleaseQuality(ctx, p.ID, 33))
	requireActionHolds(t, r, p)
	requireQualityBinding(t, r, p.AccountID, groupID, 29)
	requireQualityBinding(t, r, p.AccountID, groupID+1000000, -1)
	requireQualitySchedule(t, r, p.AccountID, false)
}
