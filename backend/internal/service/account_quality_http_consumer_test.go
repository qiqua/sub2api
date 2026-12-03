//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type qualityHTTPAccounts struct {
	AccountRepository
	account   *Account
	heldGroup int64
	heldModel string
	owner     int64
	readErr   error
}

func (r *qualityHTTPAccounts) GetByID(_ context.Context, id int64) (*Account, error) {
	if id != r.account.ID {
		return nil, errors.New("unknown account")
	}
	return r.account, nil
}

func (r *qualityHTTPAccounts) AccountQualityHeld(_ context.Context, id, group int64, model string) (bool, error) {
	if r.readErr != nil || id != r.account.ID {
		return true, errors.New("hold lookup unavailable")
	}
	return (r.heldGroup > 0 && r.heldGroup == group) || (r.heldModel != "" && (model == "" || model == r.heldModel)), nil
}

func (r *qualityHTTPAccounts) AccountQualityProbeAllowed(_ context.Context, id, planID, runID int64, requested, final string) (bool, error) {
	return r.readErr == nil && id == r.account.ID && planID == r.owner && runID == 1 && requested == "public" && final == r.heldModel, r.readErr
}

func qualityHTTPGateway(repo AccountRepository, wire HTTPUpstream) *OpenAIGatewayService {
	return NewOpenAIGatewayService(repo, nil, nil, nil, nil, nil, nil, &config.Config{}, nil, nil, nil, nil, nil, wire, nil, nil, nil, nil, nil, nil, nil, nil)
}

func TestAccountQualityHTTPConsumer(t *testing.T) {
	const normal = "gpt-5.3-codex"
	const compact = "gpt-5.4-openai-compact"
	group := int64(23)
	for _, tc := range []struct {
		name, path, heldModel, wantModel    string
		heldGroup                           int64
		missingGroup, conflict, readFailure bool
	}{
		{name: "account mapping held", heldModel: normal},
		{name: "compact mapping held", path: "/compact", heldModel: compact},
		{name: "compact sibling healthy", path: "/compact", heldModel: normal, wantModel: compact},
		{name: "ordinary sibling healthy", heldModel: compact, wantModel: normal},
		{name: "composite group held", heldGroup: 23},
		{name: "different group healthy", heldGroup: 37, wantModel: normal},
		{name: "missing identity", heldGroup: 23, missingGroup: true},
		{name: "conflicting group", heldGroup: 23, conflict: true},
		{name: "ownership lookup unavailable", readFailure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &Account{ID: 41, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Concurrency: 1, Credentials: map[string]any{"access_token": "fixture", "chatgpt_account_id": "test-account", "model_mapping": map[string]any{"gpt-5.4": normal}, "compact_model_mapping": map[string]any{"gpt-5.4": compact}}}
			repo := &qualityHTTPAccounts{account: a, heldGroup: tc.heldGroup, heldModel: tc.heldModel, owner: 70}
			if tc.readFailure {
				repo.readErr = errors.New("unavailable")
			}
			var sends atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sends.Add(1)
				var body struct {
					Model string `json:"model"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if body.Model != tc.wantModel {
					t.Errorf("sent model %q, want %q", body.Model, tc.wantModel)
				}
				if r.URL.Path != "/backend-api/codex/responses"+tc.path {
					t.Errorf("unexpected endpoint %s", r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"resp_fixture","status":"completed","output":[],"usage":{"input_tokens":1,"output_tokens":1}}`))
			}))
			defer server.Close()
			wire := qualityProbeWire(func(req *http.Request, _ string, id int64, _ int) (*http.Response, error) {
				require.Equal(t, a.ID, id)
				require.Equal(t, "chatgpt.com", req.URL.Host)
				local, err := http.NewRequestWithContext(req.Context(), req.Method, server.URL+req.URL.RequestURI(), req.Body)
				require.NoError(t, err)
				return server.Client().Do(local)
			})
			svc := qualityHTTPGateway(repo, wire)
			body := []byte(`{"model":"gpt-5.4","stream":false,"instructions":"test","input":"hello","except_plan_id":70,"group_id":37}`)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("POST", "/v1/responses"+tc.path+"?except_plan_id=70&group_id=37", bytes.NewReader(body))
			c.Request.Header.Set("X-Quality-Probe-Plan", "70")
			c.Request.Header.Set("X-Group-ID", "37")
			ctx := WithCompositeRouteDecision(c.Request.Context(), CompositeRouteDecision{Matched: true, TargetPlatform: PlatformOpenAI, PublicModel: "public", UpstreamModel: "gpt-5.4"})
			if !tc.missingGroup {
				c.Set("api_key", &APIKey{ID: 3, GroupID: &group, Group: &Group{ID: group, Platform: PlatformComposite}})
			}
			if tc.conflict {
				other := int64(37)
				ctx = WithHeaderOverrideRequestScope(ctx, 1, 3, &other)
			}
			// Even a context originating from the internal plan runner cannot bypass a business send.
			ctx = withAccountQualityProbeRun(ctx, &AccountQualityRun{ID: 1, PlanID: 70, AccountID: a.ID, RequestedModel: "public", QuizVersion: "quiz-v1"})
			result, err := svc.Forward(ctx, c, a, body)
			if tc.wantModel == "" {
				require.ErrorIs(t, err, errAccountQualityHeld)
				require.Nil(t, result)
				require.Zero(t, sends.Load())
				return
			}
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Equal(t, int32(1), sends.Load())
			require.Equal(t, tc.wantModel, result.UpstreamModel)
		})
	}
}

func TestAccountQualityGeminiHTTPConsumer(t *testing.T) {
	const target = "gemini-2.5-flash"
	account := &Account{ID: 41, Platform: PlatformGemini, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture", "model_mapping": map[string]any{"public": target}}}
	repo := &qualityHTTPAccounts{account: account, heldModel: target}
	sends := 0
	wire := qualityProbeWire(func(req *http.Request, _ string, id int64, _ int) (*http.Response, error) {
		require.Equal(t, account.ID, id)
		require.Equal(t, "/v1beta/models/gemini-2.5-flash:countTokens", req.URL.Path)
		sends++
		return qualityProbeResponse(200, "application/json", `{"totalTokens":5}`), nil
	})
	svc := NewGeminiMessagesCompatService(repo, nil, nil, nil, nil, nil, wire, nil, &config.Config{})
	// The URL determines the native target. The body has an unrelated model.
	for _, held := range []bool{true, false} {
		if !held {
			repo.heldModel = "other"
		}
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/public:countTokens", nil)
		group := int64(23)
		c.Set("api_key", &APIKey{ID: 3, GroupID: &group})
		result, err := svc.ForwardNative(c.Request.Context(), c, account, "public", "countTokens", false, []byte(`{"model":"other","contents":[{"parts":[{"text":"test"}]}]}`))
		if held {
			require.ErrorIs(t, err, errAccountQualityHeld)
			require.Nil(t, result)
			require.Zero(t, sends)
		} else {
			require.NoError(t, err)
			require.Equal(t, 1, sends)
		}
	}
}

type qualityReaderMissing struct{ AccountRepository }

func TestQualityTransportRechecksBeforeEachSend(t *testing.T) {
	group := int64(23)
	account := &Account{ID: 41}
	repo := &qualityHTTPAccounts{account: account}
	calls := 0
	wire := qualityProbeWire(func(*http.Request, string, int64, int) (*http.Response, error) {
		calls++
		return qualityProbeResponse(200, "application/json", `{}`), nil
	})
	req, err := http.NewRequestWithContext(withQualityRouteGroup(context.Background(), &group), http.MethodPost, "https://fixture.invalid/v1beta/cachedContents", bytes.NewReader([]byte(`{"model":"models/gemini-2.5-flash"}`)))
	require.NoError(t, err)
	svc := NewGeminiMessagesCompatService(repo, nil, nil, nil, nil, nil, wire, nil, &config.Config{})
	resp, err := svc.httpUpstream.Do(req, "", account.ID, 1)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	repo.heldModel = "gemini-2.5-flash"
	_, err = svc.httpUpstream.DoWithTLS(req, "", account.ID, 1, nil)
	require.ErrorIs(t, err, errAccountQualityHeld)
	require.Equal(t, 1, calls)

	// Standalone repositories without a hold store keep their original transport.
	legacy := NewAntigravityGatewayService(qualityReaderMissing{}, nil, nil, nil, nil, wire, nil, nil)
	resp, err = legacy.httpUpstream.Do(req, "", account.ID, 1)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.Equal(t, 2, calls)
}

func TestQualityManifestRefreshUsesCallerGroup(t *testing.T) {
	a := newCodexModelsAPIKeyTestAccount("https://upstream.example")
	repo := &qualityHTTPAccounts{account: a, heldGroup: 23}
	var sends atomic.Int32
	svc := qualityHTTPGateway(repo, qualityProbeWire(func(*http.Request, string, int64, int) (*http.Response, error) {
		sends.Add(1)
		return qualityProbeResponse(200, "application/json", `{"models":[{"slug":"gpt-5.4"}]}`), nil
	}))
	fetch := func(group int64) error {
		ctx := WithHeaderOverrideRequestScope(context.Background(), 1, 3, &group)
		_, err := svc.FetchCodexModelsManifest(ctx, a, "0.145.0", "")
		return err
	}
	require.Error(t, fetch(23))
	require.Zero(t, sends.Load())
	require.NoError(t, fetch(24))
	require.Equal(t, int32(1), sends.Load())
}
