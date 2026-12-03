//go:build integration

package repository

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func newQualityWorkerFixture(t *testing.T) (*scheduledTestPlanRepository, *service.ScheduledTestPlan) {
	t.Helper()
	ctx := context.Background()
	client := testEntClient(t)
	account, err := client.Account.Create().SetName(t.Name()).SetPlatform(service.PlatformOpenAI).SetType(service.AccountTypeAPIKey).Save(ctx)
	require.NoError(t, err)
	r := &scheduledTestPlanRepository{db: integrationDB}
	plan, err := r.Create(ctx, &service.ScheduledTestPlan{AccountID: account.ID, Enabled: true, CronExpression: "* * * * *", ModelID: "native-a", MaxResults: 10, Quality: &service.AccountQualityConfig{QuizVersion: "quiz-v1", Action: "model", FailureThreshold: 1, PassThreshold: 1, AutoRestore: true}})
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = integrationDB.ExecContext(ctx, `DELETE FROM account_quality_holds WHERE account_id=$1`, account.ID)
		_, _ = integrationDB.ExecContext(ctx, `DELETE FROM account_action_audit WHERE account_id=$1`, account.ID)
		_, _ = integrationDB.ExecContext(ctx, `DELETE FROM scheduler_outbox WHERE account_id=$1`, account.ID)
		_, _ = integrationDB.ExecContext(ctx, `DELETE FROM accounts WHERE id=$1`, account.ID)
	})
	return r, plan
}

func TestQualityTwoWorkersShareDurableClaim(t *testing.T) {
	r, p := newQualityWorkerFixture(t)
	ctx := context.Background()
	start := make(chan struct{})
	wins := make(chan *service.AccountQualityRun, 2)
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			worker := &scheduledTestPlanRepository{db: r.db}
			run, err := worker.ClaimQuality(ctx, p, "manual", time.Now().Add(time.Minute))
			if err != nil {
				errs <- err
			} else {
				wins <- run
			}
		}()
	}
	close(start)
	wg.Wait()
	require.Len(t, wins, 1)
	require.Len(t, errs, 1)
	require.ErrorIs(t, <-errs, service.ErrQualityBusy)
	first := <-wins
	_, err := r.db.ExecContext(ctx, `UPDATE account_quality_runs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1`, first.ID)
	require.NoError(t, err)
	second, err := r.ClaimQuality(ctx, p, "manual", time.Now().Add(time.Minute))
	require.NoError(t, err)
	require.NotEqual(t, first.ID, second.ID)
	err = r.FinishQuality(ctx, first, service.AccountQualityRound{ResolvedModel: "native-a", Verdict: "fail"})
	require.ErrorIs(t, err, service.ErrQualityConflict)
	holds, err := r.ListQualityHolds(ctx, p.ID)
	require.NoError(t, err)
	require.Empty(t, holds)
	runs, err := r.ListQualityRuns(ctx, p.ID, 10)
	require.NoError(t, err)
	require.Len(t, runs, 2)
	require.Equal(t, "unknown", runs[1].Verdict)
}

func TestQualityWorkerFencedOnRuleDisableAccountEditAndManualRelease(t *testing.T) {
	ctx := context.Background()
	for _, change := range []string{"disable", "model", "account", "release", "delete"} {
		t.Run(change, func(t *testing.T) {
			r, p := newQualityWorkerFixture(t)
			run, err := r.ClaimQuality(ctx, p, "manual", time.Now().Add(time.Minute))
			require.NoError(t, err)
			switch change {
			case "disable", "model":
				if change == "disable" {
					p.Enabled = false
				} else {
					p.ModelID = "native-b"
				}
				_, err = r.Update(ctx, p)
			case "account":
				_, err = r.db.ExecContext(ctx, `UPDATE accounts SET credentials=jsonb_build_object('model_mapping',jsonb_build_object('alias','new-target')) WHERE id=$1`, p.AccountID)
			case "release":
				err = r.ReleaseQuality(ctx, p.ID, 42)
			case "delete":
				err = r.Delete(ctx, p.ID)
			}
			require.NoError(t, err)
			err = r.FinishQuality(ctx, run, service.AccountQualityRound{ResolvedModel: "native-a", Verdict: "fail"})
			require.True(t, errors.Is(err, service.ErrQualityConflict))
			holds, err := r.ListQualityHolds(ctx, p.ID)
			require.NoError(t, err)
			require.Empty(t, holds)
		})
	}
}
