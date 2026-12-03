//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

func TestOAuth429BusinessWireOnly(t *testing.T) {
	const model = "gpt-6-sol"
	var status int
	var transportErr error
	var redirect bool
	transport, repo := qualityProbeFixture(PlatformOpenAI, AccountTypeOAuth, func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
		resp := qualityProbeResponse(status, "application/json", `{"text":"429"}`)
		resp.Request = req.Clone(req.Context())
		if redirect {
			resp.Request.Response = &http.Response{StatusCode: 307}
		}
		resp.Header.Set("Retry-After", "60")
		return resp, transportErr
	})
	reviews := NewOAuth429Service(nil, repo, nil, transport)
	g := &OpenAIGatewayService{httpUpstream: transport.httpUpstream}
	g.SetOAuth429Service(reviews)
	dispatch := func() {
		ctx := context.WithValue(context.Background(), ctxkey.Model, "alias")
		ctx = context.WithValue(ctx, ctxkey.ClientRequestID, "one-client-request")
		ctx = reviews.withWireModel(ctx, []byte(`{"model":"gpt-6-sol"}`))
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, chatgptCodexAPIURL, nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer secret-token")
		resp, _ := g.doOpenAIUpstream(req, "", repo.account)
		if resp != nil {
			_ = resp.Body.Close()
		}
	}
	status = 429
	dispatch()
	require.Empty(t, reviews.samples)
	reviews.enabledRevision.Store(8)
	before := time.Now()
	dispatch()
	require.Len(t, reviews.samples, 1)
	o := <-reviews.samples
	require.Equal(t, model, o.Model)
	require.Equal(t, "alias", o.RequestModel)
	require.Equal(t, 429, o.Status)
	require.Equal(t, int64(8), o.Revision)
	require.True(t, o.RetryAt.After(before.Add(59*time.Second)))
	require.NotEqual(t, "one-client-request", o.Request)
	status = 200
	dispatch()
	require.Equal(t, 200, (<-reviews.samples).Status)
	status = 429
	transportErr = errors.New("local admission rejected")
	dispatch()
	require.Empty(t, reviews.samples)
	transportErr, redirect = nil, true
	dispatch()
	require.Empty(t, reviews.samples)
}

func TestOAuth429FiveDistinctChronologicalResults(t *testing.T) {
	base := time.Now().UTC()
	proof := func() OAuth429Task {
		task := OAuth429Task{TriggerID: "this-round", TriggeredAt: base, ExpiresAt: base.Add(time.Hour)}
		for i := range 5 {
			at := base.Add(time.Duration(i+1) * time.Second)
			task.Runs = append(task.Runs, OAuth429Run{ID: fmt.Sprintf("run-%d", i), ResultID: fmt.Sprintf("result-%d", i), TriggerID: task.TriggerID, HTTPStatus: 429, Verdict: "rate_limited", StartedAt: at, FinishedAt: at.Add(time.Millisecond)})
		}
		return task
	}
	require.Equal(t, "five_consecutive_429", proof().DecisionReason())
	for label, mutate := range map[string]func(*OAuth429Task){
		"four then success":      func(t *OAuth429Task) { t.Runs[4].HTTPStatus, t.Runs[4].Verdict = 200, "success" },
		"body digits":            func(t *OAuth429Task) { t.Runs[1].HTTPStatus = 200 },
		"local denial":           func(t *OAuth429Task) { t.Runs[2].HTTPStatus = 0 },
		"timeout":                func(t *OAuth429Task) { t.Runs[1].Verdict = "unknown" },
		"quota":                  func(t *OAuth429Task) { t.Runs[1].Verdict = "quota" },
		"other trigger":          func(t *OAuth429Task) { t.Runs[3].TriggerID = "other" },
		"duplicate proof":        func(t *OAuth429Task) { t.Runs[2].ResultID = t.Runs[1].ID },
		"overlap":                func(t *OAuth429Task) { t.Runs[3].StartedAt = t.Runs[2].StartedAt },
		"ignored retry deadline": func(t *OAuth429Task) { t.Runs[1].RetryAt = t.ExpiresAt },
		"expired":                func(t *OAuth429Task) { t.ExpiresAt = t.Runs[3].FinishedAt },
	} {
		t.Run(label, func(t *testing.T) { task := proof(); mutate(&task); require.Empty(t, task.DecisionReason()) })
	}
}
