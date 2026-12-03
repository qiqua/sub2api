//go:build integration

package repository

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// The quiz reaches this transport with its actual native HTTP request. Answer
// in process so even an unexpected send is counted and never leaves the test.
type pauseQuizUpstream struct {
	t         *testing.T
	accountID int64
	models    []string
	wrong     bool
	afterSend func()
}

func (u *pauseQuizUpstream) Do(req *http.Request, _ string, accountID int64, _ int) (*http.Response, error) {
	u.t.Helper()
	require.Equal(u.t, u.accountID, accountID)
	require.Equal(u.t, http.MethodPost, req.Method)
	require.Equal(u.t, "https://quiz.invalid/v1/responses", req.URL.String())
	defer func() { _ = req.Body.Close() }()
	body, err := io.ReadAll(req.Body)
	require.NoError(u.t, err)
	model := gjson.GetBytes(body, "model").Str
	u.models = append(u.models, model)
	prompt := gjson.GetBytes(body, "input.0.content.0.text").Str
	var answer string
	switch {
	case strings.Contains(prompt, "6 multiplied by 7"):
		answer = "42"
		if u.wrong {
			answer = "43"
		}
	case strings.Contains(prompt, "alphabetical order"):
		answer = "B"
	case strings.Contains(prompt, "37 is divided by 10"):
		answer = "7"
	default:
		u.t.Fatalf("unexpected quiz-v1 prompt %q", prompt)
	}
	if hook := u.afterSend; hook != nil {
		u.afterSend = nil
		hook()
	}
	response := fmt.Sprintf(`{"object":"response","status":"completed","model":%q,"output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}]}`, model, answer)
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(response))}, nil
}

func (u *pauseQuizUpstream) DoWithTLS(req *http.Request, proxy string, accountID int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxy, accountID, concurrency)
}

type pauseQuizFixture struct {
	plans    *scheduledTestPlanRepository
	owner    *service.ScheduledTestPlan
	accounts service.AccountRepository
	svc      *service.ScheduledTestService
	wire     *pauseQuizUpstream
}

func newPauseQuizFixture(t *testing.T, selected ...string) *pauseQuizFixture {
	t.Helper()
	ctx := context.Background()
	plans, owner := newQualityWorkerFixture(t)
	client := testEntClient(t)
	err := client.Account.UpdateOneID(owner.AccountID).SetCredentials(map[string]any{
		"api_key": "quiz-fixture", "base_url": "https://quiz.invalid",
		"model_mapping": map[string]any{"alias-a": "wire-a", "alias-b": "wire-b", "alias-c": "wire-c", "late-b": "wire-b"},
	}).Exec(ctx)
	require.NoError(t, err)
	accounts := NewAccountRepository(client, plans.db, nil)
	wire := &pauseQuizUpstream{t: t, accountID: owner.AccountID}
	cfg := &config.Config{}
	probe := service.NewAccountTestService(accounts, nil, nil, nil, nil, wire, cfg, nil)
	svc := service.NewScheduledTestService(plans, NewScheduledTestResultRepository(plans.db))
	runner := service.NewScheduledTestRunnerService(plans, svc, probe, nil, nil, cfg)
	t.Cleanup(runner.Stop)
	owner.ModelID, owner.Quality.Action, owner.Quality.SelectedModels = "alias-a", "pause", selected
	owner, err = svc.UpdatePlan(ctx, owner)
	require.NoError(t, err)
	return &pauseQuizFixture{plans: plans, owner: owner, accounts: accounts, svc: svc, wire: wire}
}

func (f *pauseQuizFixture) modelPlan(t *testing.T, alias string) *service.ScheduledTestPlan {
	t.Helper()
	p, err := f.svc.CreatePlan(context.Background(), &service.ScheduledTestPlan{
		AccountID: f.owner.AccountID, ModelID: alias, Enabled: true, CronExpression: "* * * * *", MaxResults: 10,
		Quality: &service.AccountQualityConfig{Action: "model", QuizVersion: "quiz-v1", FailureThreshold: 1, PassThreshold: 1, AutoRestore: true},
	})
	require.NoError(t, err)
	return p
}

func (f *pauseQuizFixture) round(t *testing.T, p *service.ScheduledTestPlan, model, verdict string) {
	t.Helper()
	before := len(f.wire.models)
	f.wire.wrong = verdict == "fail"
	run, err := f.svc.RunQualityNow(context.Background(), p.ID)
	require.NoError(t, err)
	require.Equal(t, []string{model, model, model}, f.wire.models[before:])
	require.Equal(t, p.ModelID, run.RequestedModel)
	require.Equal(t, model, run.ResolvedModel)
	require.Equal(t, "openai_responses", run.Path)
	require.Equal(t, verdict, run.Verdict)
	var ids []string
	for _, q := range run.Questions {
		require.Equal(t, http.StatusOK, q.HTTPStatus)
		ids = append(ids, q.ID)
	}
	require.ElementsMatch(t, []string{"arithmetic", "ordering", "remainder"}, ids)
}

func (f *pauseQuizFixture) requirePaused(t *testing.T) {
	t.Helper()
	requireActionHolds(t, f.plans, f.owner, "model:wire-a", "pause:*")
	requireQualitySchedule(t, f.plans, f.owner.AccountID, false)
}

func (f *pauseQuizFixture) requireBlocked(t *testing.T, p *service.ScheduledTestPlan) {
	t.Helper()
	before := len(f.wire.models)
	f.wire.wrong = false
	run, err := f.svc.RunQualityNow(context.Background(), p.ID)
	require.Len(t, f.wire.models, before, "blocked plan %d reached the upstream", p.ID)
	require.NoError(t, err)
	require.Equal(t, "unknown", run.Verdict)
	requireQualitySchedule(t, f.plans, p.AccountID, false)
}

func TestQualityPauseProbeOwnerRestoresMappedModel(t *testing.T) {
	f := newPauseQuizFixture(t, "wire-a")
	f.round(t, f.owner, "wire-a", "fail")
	f.requirePaused(t)
	f.round(t, f.owner, "wire-a", "pass")
	requireActionHolds(t, f.plans, f.owner)
	requireQualitySchedule(t, f.plans, f.owner.AccountID, true)
}

func TestQualityPauseProbeManualPauseBlocksSend(t *testing.T) {
	for _, edit := range []string{"manual_only", "reassert_false", "edit_and_revert"} {
		t.Run(edit, func(t *testing.T) {
			ctx := context.Background()
			f := newPauseQuizFixture(t, "wire-a")
			if edit != "manual_only" {
				f.round(t, f.owner, "wire-a", "fail")
				f.requirePaused(t)
			}
			if edit == "edit_and_revert" {
				require.NoError(t, f.accounts.SetSchedulable(ctx, f.owner.AccountID, true))
			}
			require.NoError(t, f.accounts.SetSchedulable(ctx, f.owner.AccountID, false))
			f.requireBlocked(t, f.owner)
			if edit == "manual_only" {
				requireActionHolds(t, f.plans, f.owner)
			} else {
				f.requirePaused(t)
				holds, err := f.plans.ListQualityHolds(ctx, f.owner.ID)
				require.NoError(t, err)
				for _, h := range holds {
					require.Equal(t, "account_epoch_changed", h.ConflictReason)
				}
			}
		})
	}
}

func TestQualityPauseProbeOnlyContributingPeerCanRecover(t *testing.T) {
	f := newPauseQuizFixture(t, "wire-a", "wire-b")
	peer := f.modelPlan(t, "alias-b")
	other := f.modelPlan(t, "alias-c")
	f.round(t, other, "wire-c", "fail")
	f.round(t, peer, "wire-b", "fail")
	requireActionHolds(t, f.plans, peer, "model:wire-b")
	requireQualitySchedule(t, f.plans, f.owner.AccountID, true)
	f.round(t, f.owner, "wire-a", "fail")
	f.requirePaused(t)

	// A live plan with prior failure evidence on an unselected target.
	f.requireBlocked(t, other)
	f.round(t, peer, "wire-b", "pass")
	requireActionHolds(t, f.plans, peer)
	f.requirePaused(t)
	// The peer's model hold is now gone. A new plan resolving to the same
	// selected target still did not contribute evidence to the pause.
	late := f.modelPlan(t, "late-b")
	f.requireBlocked(t, late)
	// An unknown round still records the resolved model. It must not mint permission for the next run.
	f.requireBlocked(t, late)
	require.NoError(t, f.svc.DeletePlan(context.Background(), late.ID))
	f.round(t, f.owner, "wire-a", "pass")
	requireActionHolds(t, f.plans, f.owner)
	requireQualitySchedule(t, f.plans, f.owner.AccountID, true)
	requireActionHolds(t, f.plans, other, "model:wire-c")
}

func TestQualityPauseProbeRevokedRunStopsAfterFirstQuestion(t *testing.T) {
	for _, change := range []string{"lease_expired", "plan_disabled"} {
		t.Run(change, func(t *testing.T) {
			ctx := context.Background()
			f := newPauseQuizFixture(t, "wire-a")
			f.round(t, f.owner, "wire-a", "fail")
			f.requirePaused(t)
			before := len(f.wire.models)
			f.wire.wrong = false
			f.wire.afterSend = func() {
				if change == "plan_disabled" {
					f.owner.Enabled = false
					_, err := f.svc.UpdatePlan(ctx, f.owner)
					require.NoError(t, err)
					return
				}
				result, err := f.plans.db.ExecContext(ctx, `UPDATE account_quality_runs SET lease_until=clock_timestamp()-interval '1 second'
					WHERE account_id=$1 AND plan_id=$2 AND finished_at IS NULL`, f.owner.AccountID, f.owner.ID)
				require.NoError(t, err)
				n, err := result.RowsAffected()
				require.NoError(t, err)
				require.EqualValues(t, 1, n)
			}
			_, err := f.svc.RunQualityNow(ctx, f.owner.ID)
			require.Equal(t, []string{"wire-a"}, f.wire.models[before:])
			require.ErrorIs(t, err, service.ErrQualityConflict)
			runs, err := f.svc.ListQualityRuns(ctx, f.owner.ID, 1)
			require.NoError(t, err)
			require.Len(t, runs, 1)
			require.Equal(t, "unknown", runs[0].Verdict)
			f.requirePaused(t)
		})
	}
}
