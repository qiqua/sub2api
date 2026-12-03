//go:build unit

package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type oauth429AdminStub struct {
	config               service.OAuth429Config
	tasks                []service.OAuth429Task
	saves, limit, offset int
	err                  error
}

func (s *oauth429AdminStub) Config(context.Context) (service.OAuth429Config, error) {
	return s.config, s.err
}

func (s *oauth429AdminStub) SaveConfig(_ context.Context, cfg service.OAuth429Config) (service.OAuth429Config, error) {
	s.saves++
	if s.err == nil {
		cfg.Revision++
		s.config = cfg
	}
	return s.config, s.err
}

func (s *oauth429AdminStub) History(_ context.Context, limit, offset int) ([]service.OAuth429Task, error) {
	s.limit, s.offset = limit, offset
	return s.tasks, s.err
}

func oauth429AdminRouter(s *oauth429AdminStub, auth ...gin.HandlerFunc) *gin.Engine {
	r := gin.New()
	g := r.Group("/admin/oauth-429", auth...)
	h := &OAuth429Handler{service: s}
	g.GET("/config", h.GetConfig)
	g.PUT("/config", h.SaveConfig)
	g.GET("/history", h.History)
	return r
}

func oauth429AdminRequest(r http.Handler, method, suffix, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, "/admin/oauth-429/"+suffix, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

func TestOAuth429AdminConfig(t *testing.T) {
	s := &oauth429AdminStub{config: service.DefaultOAuth429Config()}
	r := oauth429AdminRouter(s)
	body := `{"revision":0,"enabled":true,"min_samples":20,"error_percent":80,"rate_limit_percent":90,"limit_models":false,"remove_groups":true,"group_ids":[12,23],"limit_concurrency":false}`
	written := oauth429AdminRequest(r, "PUT", "config", body)
	require.Equal(t, 200, written.Code)
	require.True(t, s.config.RemoveGroups)
	require.Equal(t, []int64{12, 23}, s.config.GroupIDs)
	require.False(t, s.config.LimitModels)
	require.False(t, s.config.LimitConcurrency)
	read := oauth429AdminRequest(r, "GET", "config", "")
	require.Equal(t, 200, read.Code)
	require.JSONEq(t, written.Body.String(), read.Body.String())
	for _, invalid := range []string{
		`null`, `{"enabled":true}`, body + ` {}`,
		strings.Replace(body, `"min_samples":20`, `"min_samples":201`, 1),
		strings.Replace(body, `"error_percent":80`, `"error_percent":0`, 1),
		strings.Replace(body, `[12,23]`, `[12,12]`, 1),
		strings.Replace(body, `[12,23]`, `[]`, 1),
		strings.Replace(body, `"limit_models":false`, `"limit_models":true`, 1),
		strings.Replace(body, `"limit_concurrency":false`, `"limit_concurrency":true,"target_concurrency":0`, 1),
		strings.Replace(body, `"limit_models":false`, `"limit_models":true,"allowed_models":["*"]`, 1),
		strings.Replace(body, `"limit_models":false`, `"force_apply":true`, 1),
	} {
		require.Equal(t, 400, oauth429AdminRequest(r, "PUT", "config", invalid).Code, invalid)
	}
	require.Equal(t, 1, s.saves)
	s.err = service.ErrOAuth429RevisionConflict
	require.Equal(t, 409, oauth429AdminRequest(r, "PUT", "config", body).Code)
	s.err = infraerrors.BadRequest("OAUTH_429_GROUP_INVALID", "private-error")
	rejected := oauth429AdminRequest(r, "PUT", "config", body)
	require.Equal(t, 400, rejected.Code)
	require.NotContains(t, rejected.Body.String(), "private-error")
}

func TestOAuth429AdminRequiresAdminAuthentication(t *testing.T) {
	s := &oauth429AdminStub{}
	r := oauth429AdminRouter(s, gin.HandlerFunc(middleware.NewAdminAuthMiddleware(nil, nil, nil, nil)))
	for _, req := range []struct{ method, path string }{{"GET", "history"}, {"GET", "config"}, {"PUT", "config"}} {
		require.Equal(t, 401, oauth429AdminRequest(r, req.method, req.path, "{}").Code)
	}
	require.Zero(t, s.saves)
}

func TestOAuth429AdminHistoryProofAndPrivacy(t *testing.T) {
	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	task := service.OAuth429Task{AccountID: 17, Revision: 4, TriggerID: "episode", Model: "gpt-6-sol", Endpoint: "/v1/responses", State: "complete", Reason: "five_consecutive_429", WindowStart: start.Add(-time.Hour), TriggeredAt: start, ExpiresAt: start.Add(time.Hour), SampleCount: 25, ErrorCount: 22, LimitedCount: 20, Lease: "private-lease", RouteHash: "private-route", ActualActions: json.RawMessage(`{"before":{"concurrency":6,"credentials":{"key":"private-secret"}},"after":{"concurrency":2},"selected_group_ids":[12],"raw_answer":"private-answer"}`)}
	for i, id := range []string{"a", "b", "c", "d", "e"} {
		at := start.Add(time.Duration(i) * time.Minute)
		task.Runs = append(task.Runs, service.OAuth429Run{ID: id, ResultID: "result-" + id, TriggerID: "episode", HTTPStatus: 429, Verdict: "rate_limited", StartedAt: at, FinishedAt: at.Add(time.Second)})
	}
	s := &oauth429AdminStub{tasks: []service.OAuth429Task{task}}
	r := oauth429AdminRouter(s)
	w := oauth429AdminRequest(r, "GET", "history?limit=5&offset=10", "")
	require.Equal(t, 200, w.Code)
	require.Equal(t, 5, s.limit)
	require.Equal(t, 10, s.offset)
	require.NotContains(t, w.Body.String(), "private-")
	var page struct {
		Data struct {
			Items []struct {
				Revision     int                   `json:"revision"`
				Reason       string                `json:"reason"`
				SampleCount  int                   `json:"sample_count"`
				ErrorCount   int                   `json:"error_count"`
				LimitedCount int                   `json:"limited_count"`
				Runs         []service.OAuth429Run `json:"runs"`
				Actions      json.RawMessage       `json:"actual_actions"`
			}
		}
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &page))
	require.Len(t, page.Data.Items, 1)
	item := page.Data.Items[0]
	require.Equal(t, 4, item.Revision)
	require.Equal(t, "five_consecutive_429", item.Reason)
	require.Equal(t, []int{25, 22, 20}, []int{item.SampleCount, item.ErrorCount, item.LimitedCount})
	require.Len(t, item.Runs, 5)
	for i, run := range item.Runs {
		require.Equal(t, task.Runs[i].HTTPStatus, run.HTTPStatus)
		require.Equal(t, task.Runs[i].Verdict, run.Verdict)
		require.Equal(t, task.Runs[i].FinishedAt, run.FinishedAt)
	}
	require.JSONEq(t, `{"before":{"concurrency":6},"after":{"concurrency":2},"selected_group_ids":[12]}`, string(item.Actions))
	for _, query := range []string{"limit=0", "limit=101", "offset=-1", "limit=foo"} {
		require.Equal(t, 400, oauth429AdminRequest(r, "GET", "history?"+query, "").Code)
	}
	s.err = errors.New("private-service-error")
	w = oauth429AdminRequest(r, "GET", "history", "")
	require.Equal(t, 500, w.Code)
	require.NotContains(t, w.Body.String(), "private-")
}
