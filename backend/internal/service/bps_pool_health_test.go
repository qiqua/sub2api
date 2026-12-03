package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBPSHealthRequiresReal204WithoutCredentials(t *testing.T) {
	for _, tc := range []struct {
		code int
		want string
	}{
		{204, "healthy"}, {200, "unexpected_status"}, {302, "unexpected_status"},
		{401, "denied"}, {403, "denied"}, {407, "proxy_auth"}, {429, "quota"}, {503, "unexpected_status"},
	} {
		t.Run(http.StatusText(tc.code), func(t *testing.T) {
			var requests atomic.Int64
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.URL.Path != "/ready" || r.Method != http.MethodGet || r.URL.RawQuery != "" || r.ContentLength != 0 {
					t.Error("unexpected health request")
				}
				for _, name := range []string{"Authorization", "Proxy-Authorization", "Cookie", "X-Api-Key", "ChatGPT-Account-ID"} {
					if r.Header.Get(name) != "" {
						t.Errorf("health probe forwarded %s", name)
					}
				}
				if tc.code == 302 {
					w.Header().Set("Location", "/different")
				}
				w.WriteHeader(tc.code)
			}))
			defer server.Close()
			request := httptest.NewRequest(http.MethodPost, "/admin/accounts/24/bps-pool/probe/7", nil)
			request.Header.Set("Authorization", "Bearer admin-fixture")
			request.AddCookie(&http.Cookie{Name: "session", Value: "fixture"})
			require.Equal(t, tc.want, bpsCheck204(request.Context(), server.URL+"/ready", server.Client().Transport))
			require.EqualValues(t, 1, requests.Load())
		})
	}
}

func TestBPSHealthUsesOnlySelectedProxyAndReportsConnectAuth(t *testing.T) {
	var seen atomic.Int64
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Add(1)
		if r.Method != http.MethodConnect || r.Host != "192.0.2.1:443" {
			t.Errorf("unexpected proxy request: %s %s", r.Method, r.Host)
		}
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("forwarded provider headers to proxy")
		}
		w.WriteHeader(http.StatusProxyAuthRequired)
	}))
	defer proxy.Close()
	// TEST-NET-1 is never dialled: only the local CONNECT proxy sees the target.
	ctx := context.Background()
	probe := newBPSProbe("https://192.0.2.1/ready")
	require.Equal(t, "proxy_auth", probe(ctx, proxy.URL))
	require.Equal(t, "transport", probe(ctx, ""))
	require.EqualValues(t, 1, seen.Load())
}

func TestBPSHealthRejectsCredentialBearingOrUnconfiguredTargets(t *testing.T) {
	for _, target := range []string{"", "http://health.example/ok", "https://user:secret@health.example/ok", "https://health.example/ok?token=fixture", "https://health.example/ok#fragment", "https://127.0.0.1/ok"} {
		require.Equal(t, "unconfigured", newBPSProbe(target)(context.Background(), ""))
	}
}
