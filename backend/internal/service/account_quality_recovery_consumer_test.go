//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type qualityRecoveryPlans struct {
	ScheduledTestPlanRepository
	AccountQualityStore
	plan      *ScheduledTestPlan
	finishCtx context.Context
}

func (r *qualityRecoveryPlans) GetByID(_ context.Context, id int64) (*ScheduledTestPlan, error) {
	if r.plan.ID != id {
		return nil, errors.New("missing plan")
	}
	return r.plan, nil
}
func (r *qualityRecoveryPlans) ClaimQuality(_ context.Context, p *ScheduledTestPlan, source string, _ time.Time) (*AccountQualityRun, error) {
	return &AccountQualityRun{ID: 1, AccountID: p.AccountID, PlanID: p.ID, RequestedModel: p.ModelID, QuizVersion: p.Quality.QuizVersion, Source: source}, nil
}
func (r *qualityRecoveryPlans) FinishQuality(ctx context.Context, run *AccountQualityRun, round AccountQualityRound) error {
	r.finishCtx = ctx
	run.AccountQualityRound = round
	return nil
}

type cancelledQualityProbe struct{}

func (cancelledQualityProbe) ProbeAccountQuality(ctx context.Context, _ int64, _, _ string) AccountQualityRound {
	<-ctx.Done()
	return AccountQualityRound{Verdict: "pass"}
}

func TestAccountQualityCancellationFinishesUnknownWithIndependentContext(t *testing.T) {
	plans := &qualityRecoveryPlans{plan: &ScheduledTestPlan{ID: 72, AccountID: 41, Enabled: true, ModelID: "public", CronExpression: "0 * * * *", Quality: &AccountQualityConfig{QuizVersion: "quiz-v1"}}}
	scheduled := NewScheduledTestService(plans, nil)
	scheduled.qualityProbe = cancelledQualityProbe{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	run, err := scheduled.RunQualityNow(ctx, 72)
	require.NoError(t, err)
	require.Equal(t, "unknown", run.Verdict)
	require.NotEqual(t, context.Canceled, plans.finishCtx.Err())
}

func TestAccountQualityRecoveryConsumer(t *testing.T) {
	a := &Account{ID: 41, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Concurrency: 1, Credentials: map[string]any{"access_token": "fixture", "model_mapping": map[string]any{"public": "gpt-6-sol"}}}
	repo := &qualityHTTPAccounts{account: a, heldModel: "gpt-6-sol", owner: 70}
	calls := 0
	probe := NewAccountTestService(repo, nil, nil, nil, nil, qualityProbeWire(func(req *http.Request, _ string, id int64, _ int) (*http.Response, error) {
		require.Equal(t, a.ID, id)
		require.Nil(t, req.GetBody)
		require.Equal(t, chatgptCodexAPIURL, req.URL.String())
		var payload struct{ Model string }
		require.NoError(t, json.NewDecoder(req.Body).Decode(&payload))
		require.Equal(t, "gpt-6-sol", payload.Model)
		answers := []string{"42", "B", "7"}
		require.Less(t, calls, len(answers))
		answer := answers[calls]
		calls++
		return qualityProbeResponse(200, "text/event-stream", fmt.Sprintf("data: {\"type\":\"response.completed\",\"response\":%s}\n\n", qualityCompleted(answer))), nil
	}), &config.Config{}, nil)
	plain := probe.ProbeAccountQuality(context.Background(), a.ID, "public", "quiz-v1")
	require.Equal(t, "unknown", plain.Verdict)
	require.Zero(t, calls)
	plans := &qualityRecoveryPlans{plan: &ScheduledTestPlan{ID: 70, AccountID: 41, Enabled: true, ModelID: "public", CronExpression: "0 * * * *", Quality: &AccountQualityConfig{QuizVersion: "quiz-v1"}}}
	scheduled := NewScheduledTestService(plans, nil)
	runner := NewScheduledTestRunnerService(plans, scheduled, probe, nil, nil, nil)
	defer runner.Stop()
	round, err := scheduled.RunQualityNow(context.Background(), 70)
	require.NoError(t, err)
	require.Equal(t, "pass", round.Verdict)
	require.Equal(t, "gpt-6-sol", round.ResolvedModel)
	require.Equal(t, 3, calls)
	// The worker for another plan cannot ignore this owner's hold.
	plans.plan.ID = 71
	round, err = scheduled.RunQualityNow(context.Background(), 71)
	require.NoError(t, err)
	require.Equal(t, "unknown", round.Verdict)
	require.Equal(t, 3, calls)
	// The separate paid 429 review consumes no exemption, even with worker context.
	status, _, verdict := probe.ProbeOAuth429Native(withAccountQualityProbeRun(context.Background(), round), a, "gpt-6-sol", oauth429Responses)
	require.Zero(t, status)
	require.Equal(t, "unknown", verdict)
	require.Equal(t, 3, calls)
}
