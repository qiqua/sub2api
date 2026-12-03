package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type handlerPoolStore struct {
	service.BPSPoolRepository
	rows map[int64]service.BPSPoolConfig
}

func (s *handlerPoolStore) Get(_ context.Context, id int64) (*service.BPSPoolConfig, error) {
	cfg, ok := s.rows[id]
	if !ok {
		return nil, nil
	}
	return &cfg, nil
}

func (s *handlerPoolStore) Put(_ context.Context, id int64, cfg service.BPSPoolConfig) error {
	s.rows[id] = cfg
	return nil
}

func (s *handlerPoolStore) Delete(_ context.Context, id int64) error {
	delete(s.rows, id)
	return nil
}

type handlerPoolProxies struct {
	service.ProxyRepository
	proxy service.Proxy
}

func (p handlerPoolProxies) ListByIDs(_ context.Context, ids []int64) ([]service.Proxy, error) {
	for _, id := range ids {
		if id == p.proxy.ID {
			return []service.Proxy{p.proxy}, nil
		}
	}
	return nil, nil
}

func (p handlerPoolProxies) ListOptions(context.Context, pagination.PaginationParams, string) ([]service.Proxy, *pagination.PaginationResult, error) {
	return []service.Proxy{p.proxy}, &pagination.PaginationResult{Total: 1}, nil
}

func TestBPSPoolAdminEndpoints(t *testing.T) {
	t.Setenv("SUB2API_BPS_HEALTH_URL", "")
	store := &handlerPoolStore{rows: make(map[int64]service.BPSPoolConfig)}
	proxies := handlerPoolProxies{proxy: service.Proxy{ID: 9, Name: "West", Host: "private-exit.example", Protocol: "https", Port: 443, Status: service.StatusActive, Username: "private-user", Password: "private-password"}}
	h := NewBPSPoolHandler(service.NewBPSExitPool(store, proxies))
	request := func(method, path, body, role string, restricted bool) *httptest.ResponseRecorder {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			c.Set(string(middleware.ContextKeyUserRole), role)
			if restricted {
				ctx := adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{KeyID: "restricted"})
				c.Request = c.Request.WithContext(ctx)
			}
			c.Next()
		})
		g := r.Group("/accounts/:id/bps-pool")
		g.GET("", h.Get)
		g.PUT("", h.Put)
		g.DELETE("", h.Delete)
		g.GET("/options", h.Options)
		g.POST("/probe/:proxy_id", h.Probe)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		for _, secret := range []string{"private-exit.example", "private-user", "private-password"} {
			require.NotContains(t, rec.Body.String(), secret)
		}
		return rec
	}
	const path = "/accounts/17/bps-pool"
	const valid = `{"mode":"fixed","proxy_ids":[9],"lease_seconds":0}`
	for _, e := range []struct{ method, suffix string }{{"GET", ""}, {"PUT", ""}, {"DELETE", ""}, {"GET", "/options"}, {"POST", "/probe/9"}} {
		require.Equal(t, http.StatusForbidden, request(e.method, path+e.suffix, valid, service.RoleAdmin, true).Code)
		require.Equal(t, http.StatusForbidden, request(e.method, path+e.suffix, valid, "user", false).Code)
	}
	admin := func(method, suffix, body string, status int) string {
		t.Helper()
		w := request(method, path+suffix, body, service.RoleAdmin, false)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	require.Contains(t, admin("GET", "", "", 200), `"config":null`)
	require.Contains(t, admin("GET", "/options?page_size=50", "", 200), `"items":[{"id":9,"name":"West"}]`)
	admin("PUT", "", `{"mode":"fixed","proxy_ids":[9],"url":"https://unselected.example"}`, 400)
	admin("PUT", "", valid+valid, 400)
	require.Contains(t, admin("PUT", "", valid, 200), `"status":"unprobed"`)
	admin("POST", "/probe/10", "", 400)
	require.Contains(t, admin("POST", "/probe/9", "", 200), `"status":"unconfigured"`)
	admin("DELETE", "", "", 200)
	require.Contains(t, admin("GET", "", "", 200), `"config":null`)
}
