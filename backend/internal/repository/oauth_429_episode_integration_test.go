//go:build integration

package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type oauth429EpisodeFixture struct {
	db      *sql.DB
	repo    service.OAuth429Repository
	cfg     service.OAuth429Config
	account *service.Account
}

func newOAuth429EpisodeFixture(t *testing.T) *oauth429EpisodeFixture {
	t.Helper()
	db := oauth429TestDB(t)
	repo := NewOAuth429Repository(db)
	a := &service.Account{Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Credentials: map[string]any{"access_token": "fixture"}}
	require.NoError(t, db.QueryRow(`INSERT INTO accounts(name,platform,type,status,concurrency,schedulable,credentials) VALUES ('fixture','openai','oauth','active',3,true,'{"access_token":"fixture"}') RETURNING id`).Scan(&a.ID))
	cfg := service.DefaultOAuth429Config()
	cfg.Enabled, cfg.LimitConcurrency = true, true
	cfg, err := repo.SaveConfig(context.Background(), cfg)
	require.NoError(t, err)
	return &oauth429EpisodeFixture{db: db, repo: repo, cfg: cfg, account: a}
}

func (f *oauth429EpisodeFixture) sample(t *testing.T, model string, request, status int, retryAt time.Time) {
	t.Helper()
	var now time.Time
	require.NoError(t, f.db.QueryRow(`SELECT clock_timestamp()`).Scan(&now))
	o := service.OAuth429Observation{AccountID: f.account.ID, Model: model, RequestModel: model, Endpoint: "/backend-api/codex/responses", RouteHash: service.OAuth429RouteHash(f.account), Request: fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprint(request)))), Revision: f.cfg.Revision, StartedAt: now, At: now, RetryAt: retryAt, Status: status}
	require.NoError(t, f.repo.Observe(context.Background(), o))
}

func (f *oauth429EpisodeFixture) trigger(t *testing.T) *service.OAuth429Task {
	t.Helper()
	for i := range 20 {
		f.sample(t, "gpt-6-sol", i, 429, time.Time{})
	}
	claim, err := f.repo.Claim(context.Background())
	require.NoError(t, err)
	require.NotNil(t, claim)
	return claim
}

func TestOAuth429EpisodeSamplingAndConfirmedHistory(t *testing.T) {
	f := newOAuth429EpisodeFixture(t)
	ctx := context.Background()
	for i := range 19 {
		f.sample(t, "gpt-6-sol", i, 429, time.Time{})
	}
	f.sample(t, "gpt-6-sol", 0, 429, time.Time{})
	f.sample(t, "gpt-6-astra", 19, 429, time.Time{})
	claim, err := f.repo.Claim(ctx)
	require.NoError(t, err)
	require.Nil(t, claim)
	f.sample(t, "gpt-6-sol", 19, 429, time.Time{})
	for i := range 5 {
		claim, err = f.repo.Claim(ctx)
		require.NoError(t, err)
		require.NotNil(t, claim)
		require.Len(t, claim.Runs, i)
		r, err := f.repo.StartRun(ctx, *claim)
		require.NoError(t, err)
		require.NotNil(t, r)
		r.HTTPStatus, r.Verdict, r.ResultID = 429, "rate_limited", uuid.NewString()
		r.FinishedAt = time.Now().UTC().Add(time.Hour)
		require.NoError(t, f.repo.FinishRun(ctx, *claim, *r))
	}
	require.NoError(t, f.repo.Complete(ctx, *claim))
	require.NoError(t, f.repo.Complete(ctx, *claim))
	rows, err := f.repo.History(ctx, 10, 0)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "complete", rows[0].State)
	require.Equal(t, "five_consecutive_429", rows[0].Reason)
	require.Equal(t, 20, rows[0].SampleCount)
	require.Len(t, rows[0].Runs, 5)
	require.NotEmpty(t, rows[0].ActualActions)
	var concurrency, count int
	require.NoError(t, f.db.QueryRow(`SELECT concurrency,(SELECT count(*) FROM account_action_audit WHERE source='oauth_429' AND account_id=$1) FROM accounts WHERE id=$1`, f.account.ID).Scan(&concurrency, &count))
	require.Equal(t, 1, concurrency)
	require.Equal(t, 1, count)
}


func TestOAuth429FinishRunUsesDatabaseClock(t *testing.T) {
	f := newOAuth429EpisodeFixture(t)
	ctx := context.Background()
	claim := f.trigger(t)
	r, err := f.repo.StartRun(ctx, *claim)
	require.NoError(t, err)
	require.NotNil(t, r)
	r.HTTPStatus, r.Verdict, r.ResultID = 200, "success", "caller-result"
	r.FinishedAt = time.Now().UTC().Add(24 * time.Hour)
	require.NoError(t, f.repo.FinishRun(ctx, *claim, *r))
	rows, err := f.repo.History(ctx, 10, 0)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.True(t, rows[0].Runs[0].FinishedAt.Before(time.Now().UTC().Add(time.Second)))

}

func TestOAuth429ExpiredLeaseNeverReplaysReservedRun(t *testing.T) {
	f := newOAuth429EpisodeFixture(t)
	ctx := context.Background()
	claim := f.trigger(t)
	r, err := f.repo.StartRun(ctx, *claim)
	require.NoError(t, err)
	require.NotNil(t, r)
	_, err = f.db.Exec(`UPDATE oauth_429_tasks SET due_at=clock_timestamp()-interval '1 second',data=jsonb_set(data,'{lease_until}',to_jsonb(clock_timestamp()-interval '1 second')) WHERE trigger_id=$1`, claim.TriggerID)
	require.NoError(t, err)
	other, err := f.repo.Claim(ctx)
	require.NoError(t, err)
	require.Nil(t, other)
	r.Verdict, r.HTTPStatus, r.ResultID, r.FinishedAt = "rate_limited", 429, uuid.NewString(), time.Now().UTC()
	require.NoError(t, f.repo.FinishRun(ctx, *claim, *r))
	rows, err := f.repo.History(ctx, 10, 0)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "cancelled", rows[0].State)
	require.Equal(t, "unconfirmed_dispatch", rows[0].Reason)
	require.Equal(t, "unknown", rows[0].Runs[0].Verdict)
	require.Empty(t, rows[0].ActualActions)
}

func TestOAuth429LateRetryAfterAndAccountEpoch(t *testing.T) {
	f := newOAuth429EpisodeFixture(t)
	ctx := context.Background()
	claim := f.trigger(t)
	f.sample(t, "gpt-6-sol", 21, 429, time.Now().Add(time.Hour))
	r, err := f.repo.StartRun(ctx, *claim)
	require.NoError(t, err)
	require.Nil(t, r)
	_, err = f.db.Exec(`UPDATE accounts SET schedulable=false WHERE id=$1`, f.account.ID)
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE accounts SET schedulable=true WHERE id=$1`, f.account.ID)
	require.NoError(t, err)
	require.NoError(t, f.repo.Complete(ctx, *claim))
	rows, err := f.repo.History(ctx, 10, 0)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "cancelled", rows[0].State)
	require.Equal(t, "account_changed", rows[0].Reason)
	require.Empty(t, rows[0].Runs)
	require.Empty(t, rows[0].ActualActions)
}
