package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type qualityHandlerRepo struct {
	service.ScheduledTestPlanRepository
	service.AccountQualityStore
	plan            service.ScheduledTestPlan
	id, releaseUser int64
	limit           int
	err             error
}

func (r *qualityHandlerRepo) Create(_ context.Context, plan *service.ScheduledTestPlan) (*service.ScheduledTestPlan, error) {
	r.plan = *plan
	r.plan.ID = 8
	r.plan.QualityEpoch = 3
	return &r.plan, nil
}

func (r *qualityHandlerRepo) GetByID(_ context.Context, id int64) (*service.ScheduledTestPlan, error) {
	p := r.plan
	r.id = id
	return &p, r.err
}

func (r *qualityHandlerRepo) Update(_ context.Context, p *service.ScheduledTestPlan) (*service.ScheduledTestPlan, error) {
	r.plan = *p
	return p, r.err
}

func (r *qualityHandlerRepo) ListQualityActions(_ context.Context, id int64, limit int) ([]service.AccountQualityAction, error) {
	r.id, r.limit = id, limit
	return []service.AccountQualityAction{{PlanID: id, Operation: "restore_conflict", Reason: "ownership_changed"}}, r.err
}

func (r *qualityHandlerRepo) ListQualityRuns(_ context.Context, id int64, limit int) ([]service.AccountQualityRun, error) {
	r.id, r.limit = id, limit
	return []service.AccountQualityRun{{ID: 19, PlanID: id, AccountQualityRound: service.AccountQualityRound{Verdict: "unknown"}}}, r.err
}

func (r *qualityHandlerRepo) ListQualityHolds(_ context.Context, id int64) ([]service.AccountQualityHold, error) {
	r.id = id
	return []service.AccountQualityHold{{Kind: "model", Target: "example", RunID: 19}}, r.err
}

func (r *qualityHandlerRepo) ReleaseQuality(_ context.Context, id, actor int64) error {
	r.id, r.releaseUser = id, actor
	return r.err
}

func qualityHandlerRequest(h gin.HandlerFunc, method, path, role, body string) *httptest.ResponseRecorder {
	router := gin.New()
	router.Handle(method, "/plans/:id", func(c *gin.Context) {
		if role != "" {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 7})
			c.Set(string(middleware.ContextKeyUserRole), role)
		}
		h(c)
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	return rec
}

func TestScheduledQualityAdminAccessAndPlanScope(t *testing.T) {
	r := &qualityHandlerRepo{}
	h := NewScheduledTestHandler(service.NewScheduledTestService(r, nil))
	for _, tc := range []struct {
		name, method string
		fn           gin.HandlerFunc
	}{
		{"run", http.MethodPost, h.RunQualityNow}, {"runs", http.MethodGet, h.ListQualityRuns},
		{"actions", http.MethodGet, h.ListQualityActions}, {"holds", http.MethodGet, h.ListQualityHolds},
		{"release", http.MethodPost, h.ReleaseQuality},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, 401, qualityHandlerRequest(tc.fn, tc.method, "/plans/8", "", "").Code)
			require.Equal(t, 403, qualityHandlerRequest(tc.fn, tc.method, "/plans/8", "user", "").Code)
			require.Equal(t, 400, qualityHandlerRequest(tc.fn, tc.method, "/plans/0", "admin", "").Code)
		})
	}
	require.Zero(t, r.id)
	for _, h := range []gin.HandlerFunc{h.ListQualityRuns, h.ListQualityActions} {
		require.Equal(t, 400, qualityHandlerRequest(h, "GET", "/plans/8?limit=1001", "admin", "").Code)
		require.Zero(t, r.limit)
	}
	rec := qualityHandlerRequest(h.ListQualityRuns, "GET", "/plans/8?limit=5", "admin", "")
	require.Equal(t, 200, rec.Code)
	require.Contains(t, rec.Body.String(), `"verdict":"unknown"`)
	require.Equal(t, 5, r.limit)
	require.EqualValues(t, 8, r.id)
	rec = qualityHandlerRequest(h.ListQualityActions, "GET", "/plans/8", "admin", "")
	require.Contains(t, rec.Body.String(), `"operation":"restore_conflict"`)
	rec = qualityHandlerRequest(h.ListQualityHolds, "GET", "/plans/8", "admin", "")
	require.Contains(t, rec.Body.String(), `"run_id":19`)
	rec = qualityHandlerRequest(h.ReleaseQuality, "POST", "/plans/8", "admin", `{"actor_id":999,"plan_id":45}`)
	require.Equal(t, 204, rec.Code)
	require.EqualValues(t, 7, r.releaseUser)
	require.EqualValues(t, 8, r.id)
}

func TestScheduledQualityErrorsDoNotEchoProviderDetails(t *testing.T) {
	r := &qualityHandlerRepo{}
	h := NewScheduledTestHandler(service.NewScheduledTestService(r, nil))
	for _, tc := range []struct {
		err    error
		status int
		reason string
	}{
		{service.ErrQualityConflict, 409, "QUALITY_CONFLICT"}, {service.ErrQualityBusy, 409, "QUALITY_BUSY"},
		{service.ErrQualityConfig, 400, "invalid quality configuration"}, {errors.New("storage"), 500, "unable to complete"},
	} {
		r.err = fmt.Errorf("authorization=test-secret: %w", tc.err)
		rec := qualityHandlerRequest(h.RunQualityNow, "POST", "/plans/8", "admin", "")
		require.Equal(t, tc.status, rec.Code)
		require.Contains(t, rec.Body.String(), tc.reason)
		require.NotContains(t, rec.Body.String(), "test-secret")
	}
}

func TestScheduledQualityPlanCRUDPreservesConnectionAndPartialUpdates(t *testing.T) {
	r := &qualityHandlerRepo{}
	h := NewScheduledTestHandler(service.NewScheduledTestService(r, nil))
	create := func(quality string) *httptest.ResponseRecorder {
		return qualityHandlerRequest(h.Create, "POST", "/plans/8", "admin", `{"account_id":9,"model_id":"model-A","cron_expression":"0 * * * *"`+quality+`}`)
	}
	update := func(body string) *httptest.ResponseRecorder {
		return qualityHandlerRequest(h.Update, "PUT", "/plans/8", "admin", body)
	}
	require.Equal(t, 200, create("").Code)
	require.True(t, r.plan.Enabled)
	require.Nil(t, r.plan.Quality)
	require.Equal(t, 200, create(`,"quality":{"action":"group","group_ids":[4],"selected_models":["model-A"]}`).Code)
	require.False(t, r.plan.Enabled)
	require.Equal(t, "quiz-v1", r.plan.Quality.QuizVersion)
	require.Equal(t, 200, update(`{"enabled":true}`).Code)
	require.Equal(t, "group", r.plan.Quality.Action)
	require.Equal(t, []int64{4}, r.plan.Quality.GroupIDs)
	require.Equal(t, []string{"model-A"}, r.plan.Quality.SelectedModels)
	require.Equal(t, 409, update(`{"quality_epoch":2,"quality":null}`).Code)
	require.NotNil(t, r.plan.Quality)
	require.Equal(t, 400, update(`{"quality":"no"}`).Code)
	require.Equal(t, 200, update(`{"quality_epoch":3,"quality":null}`).Code)
	require.Nil(t, r.plan.Quality)
	require.Equal(t, 200, update(`{"quality":{}}`).Code)
	require.False(t, r.plan.Enabled)
	require.Equal(t, "observe", r.plan.Quality.Action)
}
