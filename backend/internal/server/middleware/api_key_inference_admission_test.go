//go:build unit

package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestInferenceAdmissionRevalidatesQueuedRequest(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*service.APIKey)
		status int
		code   string
	}{
		{"valid", func(*service.APIKey) {}, http.StatusOK, "forwarded"},
		{"disabled key", func(k *service.APIKey) { k.Status = service.StatusDisabled }, http.StatusUnauthorized, "API_KEY_DISABLED"},
		{"disabled user", func(k *service.APIKey) { k.User.Status = service.StatusDisabled }, http.StatusUnauthorized, "USER_INACTIVE"},
		{"moved key", func(k *service.APIKey) { k.Group.ID++ }, http.StatusServiceUnavailable, "API_KEY_GROUP_CHANGED"},
		{"billing changed", func(k *service.APIKey) { k.Group.SubscriptionType = service.SubscriptionTypeSubscription }, http.StatusServiceUnavailable, "API_KEY_GROUP_CHANGED"},
		{"routing changed", func(k *service.APIKey) { k.AutoRouteGroupIDs = []int64{18} }, http.StatusServiceUnavailable, "API_KEY_GROUP_CHANGED"},
		{"model revoked", func(k *service.APIKey) {
			k.Group.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{"other"}}
		}, http.StatusNotFound, "model_not_found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := miniredis.RunT(t)
			client := redis.NewClient(&redis.Options{Addr: srv.Addr()})
			t.Cleanup(func() { _ = client.Close() })
			slots := service.NewConcurrencyService(repository.NewConcurrencyCache(client, 1, 10))
			var changed atomic.Bool
			repo := fakeAPIKeyRepo{getByKey: func(_ context.Context, credential string) (*service.APIKey, error) {
				g := &service.Group{ID: 7, Platform: service.PlatformOpenAI, Status: service.StatusActive, Hydrated: true, SubscriptionType: service.SubscriptionTypeStandard}
				u := &service.User{ID: 12, Role: service.RoleUser, Status: service.StatusActive, Balance: 1}
				k := &service.APIKey{ID: 3, UserID: u.ID, User: u, Group: g, GroupID: &g.ID, Status: service.StatusActive, Key: credential, ConcurrencyLimit: 1, RoutingMode: service.APIKeyRoutingModeAuto, AutoRouteGroupIDs: []int64{7}}
				if changed.Load() {
					tc.mutate(k)
				}
				return k, nil
			}}
			cfg := &config.Config{RunMode: config.RunModeSimple}
			cfg.Gateway.APIKeyQueue = config.APIKeyQueueConfig{MaxWaiting: 1, TimeoutSeconds: 3}
			keys := service.NewAPIKeyService(repo, nil, nil, nil, nil, nil, cfg)
			keys.SetConcurrencyService(slots)
			ctx := context.Background()
			active, err := slots.AcquireAPIKeyAdmission(ctx, 3, 1, 0, time.Second)
			require.NoError(t, err)
			t.Cleanup(active.Release)
			var forwarded atomic.Int32
			r := gin.New()
			r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(keys, nil, cfg)), GroupModelAllowlist())
			r.POST("/v1/responses", func(c *gin.Context) { forwarded.Add(1); c.String(http.StatusOK, "forwarded") })
			req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"test","stream":true}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("x-api-key", "test-admission-key")
			done := make(chan *httptest.ResponseRecorder, 1)
			go func() { rec := httptest.NewRecorder(); r.ServeHTTP(rec, req); done <- rec }()
			require.Eventually(t, func() bool {
				counts, e := slots.GetAPIKeyWaitingBatch(ctx, []int64{3})
				return e == nil && counts[3] == 1
			}, 2*time.Second, 5*time.Millisecond)
			require.Zero(t, forwarded.Load())
			changed.Store(true)
			active.Release()
			select {
			case rec := <-done:
				require.Equal(t, tc.status, rec.Code, rec.Body.String())
				require.Contains(t, rec.Body.String(), tc.code)
				if tc.status != http.StatusOK {
					require.Zero(t, forwarded.Load())
				} else {
					require.EqualValues(t, 1, forwarded.Load())
				}
			case <-time.After(3 * time.Second):
				t.Fatal("queued request did not terminate")
			}
			counts, e := slots.GetAPIKeyConcurrencyBatch(ctx, []int64{3})
			require.NoError(t, e)
			require.Zero(t, counts[3])
		})
	}
}

func TestInferenceAdmissionProtocolAndRouteScope(t *testing.T) {
	cfg := &config.Config{RunMode: config.RunModeSimple}
	cfg.Gateway.APIKeyQueue = config.APIKeyQueueConfig{MaxWaiting: 0, TimeoutSeconds: 1}
	srv := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: srv.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	slots := service.NewConcurrencyService(repository.NewConcurrencyCache(client, 1, 10))
	keys := service.NewAPIKeyService(fakeAPIKeyRepo{getByKey: func(context.Context, string) (*service.APIKey, error) {
		return &service.APIKey{ID: 4, UserID: 2, Status: service.StatusActive, ConcurrencyLimit: 1, User: &service.User{ID: 2, Status: service.StatusActive}}, nil
	}}, nil, nil, nil, nil, nil, cfg)
	keys.SetConcurrencyService(slots)
	active, err := slots.AcquireAPIKeyAdmission(context.Background(), 4, 1, 0, time.Second)
	require.NoError(t, err)
	defer active.Release()
	for _, tc := range []struct {
		method, route, path string
		blocked             bool
	}{
		{"POST", "/v1/messages", "/v1/messages", true}, {"POST", "/chat/completions", "/chat/completions", true},
		{"POST", "/backend-api/codex/responses/*subpath", "/backend-api/codex/responses/compact", true}, {"POST", "/backend-api/codex/realtime/calls", "/backend-api/codex/realtime/calls", true},
		{"POST", "/v1beta/models/*modelAction", "/v1beta/models/test:generateContent", true}, {"POST", "/v1/images/generations/async", "/v1/images/generations/async", true},
		{"POST", "/v1/images/batches", "/v1/images/batches", true}, {"POST", "/api/v3/contents/generations/tasks", "/api/v3/contents/generations/tasks", true},
		{"GET", "/v1/models", "/v1/models", false}, {"GET", "/v1/images/tasks/:id", "/v1/images/tasks/test", false}, {"GET", "/v1/live/:id", "/v1/live/test", false},
		{"POST", "/v1/responses/*subpath", "/v1/responses/input_tokens", false}, {"GET", "/v1/responses", "/v1/responses", false},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			r := gin.New()
			mw := gin.HandlerFunc(NewAPIKeyAuthMiddleware(keys, nil, cfg))
			if strings.HasPrefix(tc.path, "/v1beta/") {
				mw = APIKeyAuthWithSubscriptionGoogle(keys, nil, cfg)
			}
			r.Handle(tc.method, tc.route, mw, func(c *gin.Context) { c.Status(http.StatusNoContent) })
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set("x-api-key", "test-admission-key")
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if tc.blocked {
				require.Equal(t, http.StatusTooManyRequests, rec.Code, rec.Body.String())
				require.Contains(t, rec.Body.String(), "gateway_concurrency_limit")
			} else {
				require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
			}
		})
	}
}
