package admin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// Older import-handler tests exercise parsing and existing-account update semantics
// independently from policy persistence (covered by the repository integration tests).
type testOAuthImportRepository struct {
	service.OAuthImportConfigRepository
	admin service.AdminService
}

func (r testOAuthImportRepository) CreateImport(ctx context.Context, input *service.CreateAccountInput, source service.OAuthImportSource) (*service.Account, bool, error) {
	account, err := r.admin.CreateAccount(ctx, input)
	return account, err == nil, err
}

func newTestCodexImportHandler(svc service.AdminService) *AccountHandler {
	return &AccountHandler{adminService: svc, oauthImportConfig: testOAuthImportRepository{admin: svc}}
}

func TestOAuthImportConfigRequiresFullAdministrator(t *testing.T) {
	for _, tc := range []struct{ method, path string }{{"GET", "/oauth-import-config/openai"}, {"PATCH", "/oauth-import-config/openai"}, {"POST", "/oauth-import-config/completed/openai"}, {"POST", "/accounts/data"}, {"POST", "/accounts/import/codex-session"}} {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			c.Set(string(middleware.ContextKeyUserRole), service.RoleAdmin)
			p := &adminaccess.Principal{Policy: adminaccess.Policy{Rules: []adminaccess.Rule{{AllGroups: true, Permissions: []string{"accounts.create", "accounts.credentials"}}}}}
			c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), p))
		})
		h := &AccountHandler{}
		RegisterOAuthImportConfigRoutes(r.Group(""), h)
		r.POST("/accounts/data", h.ImportData)
		r.POST("/accounts/import/codex-session", h.ImportCodexSession)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{}`)))
		require.Equal(t, http.StatusForbidden, w.Code, tc.path)
	}
}

type importExchangeFixture struct {
	service.OpenAIOAuthClient
	methods []string
	calls   int
}

func (f *importExchangeFixture) ExchangeCode(_ context.Context, _, _, _, _, clientID string) (*openai.TokenResponse, error) {
	f.calls++
	claims, err := json.Marshal(map[string]any{"sub": "operator", "iss": "https://auth.openai.com", "aud": []string{clientID}, "exp": time.Now().Add(time.Hour).Unix(), "amr": f.methods})
	if err != nil {
		return nil, err
	}
	return &openai.TokenResponse{AccessToken: "fixture-access", IDToken: "e30." + base64.RawURLEncoding.EncodeToString(claims) + ".fixture", ExpiresIn: 3600}, nil
}

type sourceCaptureImport struct {
	service.OAuthImportConfigRepository
	sources []service.OAuthImportSource
}

func (r *sourceCaptureImport) CreateImport(_ context.Context, input *service.CreateAccountInput, source service.OAuthImportSource) (*service.Account, bool, error) {
	r.sources = append(r.sources, source)
	return &service.Account{ID: 4, Schedulable: true}, true, nil
}

func TestOAuthImportCompletedUsesServerExchangeAndReturnedState(t *testing.T) {
	client := &importExchangeFixture{methods: []string{"mfa"}}
	svc := service.NewOpenAIOAuthService(nil, client)
	t.Cleanup(svc.Stop)
	repo := &sourceCaptureImport{}
	h := &AccountHandler{openaiOAuthService: svc, oauthImportConfig: repo}
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyUserRole), service.RoleAdmin) })
	RegisterOAuthImportConfigRoutes(r.Group(""), h)
	begin := func() map[string]string {
		s, err := svc.GenerateAuthURL(context.Background(), nil, "", service.PlatformOpenAI)
		require.NoError(t, err)
		u, err := url.Parse(s.AuthURL)
		require.NoError(t, err)
		return map[string]string{"session_id": s.SessionID, "code": "fixture-code", "state": u.Query().Get("state")}
	}
	call := func(body map[string]string) *httptest.ResponseRecorder {
		data, err := json.Marshal(body)
		require.NoError(t, err)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("POST", "/oauth-import-config/completed/openai", strings.NewReader(string(data))))
		return w
	}
	body := begin()
	state := body["state"]
	body["state"] = "wrong-state"
	require.Equal(t, http.StatusBadRequest, call(body).Code)
	require.Zero(t, client.calls)
	body["state"] = state
	body["access_token"] = "untrusted"
	require.Equal(t, http.StatusBadRequest, call(body).Code)
	require.Zero(t, client.calls)
	delete(body, "access_token")
	w := call(body)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotContains(t, w.Body.String(), "fixture-access")
	require.Equal(t, http.StatusBadRequest, call(body).Code)
	client.methods = []string{"pwd"}
	require.Equal(t, http.StatusBadRequest, call(begin()).Code)
	require.Equal(t, []service.OAuthImportSource{service.OAuthImportTwoFA}, repo.sources)
}
