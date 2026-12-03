//go:build unit

package handler

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const m01PublicError = `{"type":"invalid_request_error","code":"context_length_exceeded","message":"Input exceeds the model context window. Shorten or compact the conversation and try again."}`

var m01HTTPRoutes = []struct{ name, path, input string }{
	{"Responses", "/v1/responses", `"input":"hello"`},
	{"Chat", "/v1/chat/completions", `"messages":[{"role":"user","content":"hello"}]`},
	{"Messages", "/v1/messages", `"max_tokens":32,"messages":[{"role":"user","content":"hello"}]`},
}

type m01SchedulableAccounts struct{ *grokCredentialHandlerRepo }

func (m01SchedulableAccounts) AccountQualityHeld(context.Context, int64, int64, string) (bool, error) {
	return false, nil
}

func m01Serve(t *testing.T, path, input string, stream bool, replies ...*http.Response) (*httptest.ResponseRecorder, *astraProCapturedUpstream, *grokCredentialHandlerRepo) {
	t.Helper()
	groupID := int64(9101)
	repo := m01SchedulableAccounts{&grokCredentialHandlerRepo{accounts: preContentAccounts(2)}}
	upstream := newAstraProCapturedUpstream(replies...)
	channel := service.NewChannelService(&openAIWSUsageHandlerChannelRepoStub{
		channels: []service.Channel{{ID: 41, Status: service.StatusActive, GroupIDs: []int64{groupID},
			ModelMapping: map[string]map[string]string{service.PlatformOpenAI: {"gpt-5.1": "gpt-5.4"}},
		}}, groupPlatforms: map[int64]string{groupID: service.PlatformOpenAI},
	}, nil, nil, nil, nil)
	cfg := &config.Config{RunMode: config.RunModeSimple}
	cfg.Gateway.MaxAccountSwitches = 1
	cfg.Security.URLAllowlist.AllowInsecureHTTP = true
	billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	rateLimit := service.NewRateLimitService(repo, nil, cfg, nil, nil)
	gateway := service.NewOpenAIGatewayService(repo, nil, nil, nil, nil, nil, nil, cfg, nil, nil,
		service.NewBillingService(cfg, nil), rateLimit, billing, upstream, &service.DeferredService{}, nil, nil, nil, channel, nil, nil, nil)
	acquire := func(context.Context, int64, int, string) (bool, error) { return true, nil }
	concurrency := service.NewConcurrencyService(&concurrencyCacheMock{acquireUserSlotFn: acquire, acquireAccountSlotFn: acquire})
	h := NewOpenAIGatewayHandler(gateway, concurrency, billing, &service.APIKeyService{}, nil, nil, nil, nil, cfg)
	key := &service.APIKey{ID: 7, GroupID: &groupID, User: &service.User{ID: 8, Status: service.StatusActive},
		Group: &service.Group{ID: groupID, Platform: service.PlatformOpenAI, Status: service.StatusActive, AllowMessagesDispatch: true}}
	r := gin.New()
	setupOpsErrorLogTestQueue(t, 2)
	t.Cleanup(func() { resetOpsErrorLoggerStateForTest(t) })
	r.Use(OpsErrorLoggerMiddleware(service.NewOpsService(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)))
	r.Use(func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyAPIKey), key)
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: key.User.ID, Concurrency: 1})
	})
	r.POST("/v1/responses", h.Responses)
	r.POST("/v1/chat/completions", h.ChatCompletions)
	r.POST("/v1/messages", h.Messages)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(fmt.Sprintf(`{"model":"gpt-5.1","stream":%t,%s}`, stream, input)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec, upstream, repo.grokCredentialHandlerRepo
}

func m01JSONReply(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}

func m01RequireSingleForward(t *testing.T, upstream *astraProCapturedUpstream, repo *grokCredentialHandlerRepo) {
	t.Helper()
	urls, ids, bodies := upstream.snapshot()
	require.Equal(t, []string{"http://upstream.example/v1/responses"}, urls)
	require.Len(t, ids, 1)
	require.Equal(t, "gpt-5.4", gjson.GetBytes(bodies[0], "model").String())
	repo.mu.Lock()
	defer repo.mu.Unlock()
	require.Empty(t, repo.setErrorIDs)
	require.Empty(t, repo.setTempIDs)
	require.Empty(t, repo.rateLimitIDs)
}

// Assert attribution on the entry emitted by the public request, including
// the case where the downstream stream has already committed HTTP 200.
func m01RequireAttribution(t *testing.T, contextLimit bool) {
	t.Helper()
	require.Len(t, opsErrorLogQueue, 1)
	entry := (<-opsErrorLogQueue).entry
	require.Equal(t, contextLimit, entry.IsBusinessLimited)
	if contextLimit {
		require.Equal(t, "context_limit", entry.ErrorType)
		require.Equal(t, "client", entry.ErrorOwner)
		require.Equal(t, http.StatusBadRequest, entry.StatusCode)
	} else {
		require.Equal(t, "provider", entry.ErrorOwner)
		require.Equal(t, http.StatusBadGateway, entry.StatusCode)
	}
}

func TestM01HTTPContextRejectionJSON(t *testing.T) {
	for _, route := range m01HTTPRoutes {
		for _, tc := range []struct {
			status   int
			evidence string
		}{
			{400, `"message":"prompt is too long: private-provider-detail"`},
			{422, `"message":"maximum prompt length: private-provider-detail"`},
			{502, `"code":"context_length_exceeded","message":"private-provider-detail"`},
		} {
			t.Run(fmt.Sprintf("%s/%d", route.name, tc.status), func(t *testing.T) {
				rec, upstream, repo := m01Serve(t, route.path, route.input, false, m01JSONReply(tc.status, `{"error":{`+tc.evidence+`}}`))
				require.Equal(t, 400, rec.Code, rec.Body.String())
				require.Contains(t, rec.Result().Header.Get("Content-Type"), "application/json")
				want := `{"error":` + m01PublicError + `}`
				if route.name == "Messages" {
					want = `{"type":"error","error":` + m01PublicError + `}`
				}
				require.JSONEq(t, want, rec.Body.String())
				m01RequireSingleForward(t, upstream, repo)
				m01RequireAttribution(t, true)
			})
		}
	}
}

func TestM01HTTPContextRejectionStartedSSE(t *testing.T) {
	const delta = "visible-before-rejection"
	stream := strings.Split(preContentHandlerSuccess, `data: {"type":"response.completed"`)[0]
	stream = strings.Replace(stream, "answer from second account", delta, 1) + `data: {"type":"response.failed","response":{"status":"failed","error":{"code":"context_length_exceeded","message":"private-provider-detail"}}}` + "\n\n"
	for _, route := range m01HTTPRoutes {
		t.Run(route.name, func(t *testing.T) {
			rec, upstream, repo := m01Serve(t, route.path, route.input, true, preContentSSEResponse(io.NopCloser(strings.NewReader(stream))))
			require.Equal(t, 200, rec.Code, rec.Body.String())
			require.Contains(t, rec.Result().Header.Get("Content-Type"), "text/event-stream")
			wire := rec.Body.String()
			require.NotContains(t, wire, "private-provider-detail")
			before, terminal, ok := strings.Cut(wire, "context_length_exceeded")
			require.True(t, ok, wire)
			require.Contains(t, before, delta)
			require.NotContains(t, terminal, "context_length_exceeded")
			frames := strings.Split(strings.TrimSpace(wire), "\n\n")
			if route.name == "Chat" {
				require.Equal(t, "data: [DONE]", frames[len(frames)-1])
				frames = frames[:len(frames)-1]
			}
			lines := strings.Split(frames[len(frames)-1], "\n")
			payload := strings.TrimSpace(strings.TrimPrefix(lines[len(lines)-1], "data:"))
			switch route.name {
			case "Responses":
				require.Equal(t, "event: response.failed", lines[0])
				require.Equal(t, "response.failed", gjson.Get(payload, "type").Str)
				require.Equal(t, "failed", gjson.Get(payload, "response.status").Str)
				require.JSONEq(t, m01PublicError, gjson.Get(payload, "response.error").Raw)
			case "Messages":
				require.Equal(t, "error", strings.TrimSpace(strings.TrimPrefix(lines[0], "event:")))
				require.JSONEq(t, `{"type":"error","error":`+m01PublicError+`}`, payload)
			case "Chat":
				require.JSONEq(t, `{"error":`+m01PublicError+`}`, payload)
			}
			m01RequireSingleForward(t, upstream, repo)
			m01RequireAttribution(t, true)
		})
	}
}

func TestM01HTTPOrdinary502WithContextCodeInInputStillSwitchesAccount(t *testing.T) {
	for _, route := range m01HTTPRoutes {
		t.Run(route.name, func(t *testing.T) {
			const ordinary = `{"error":{"code":"server_error","message":"gateway unavailable"},"input":"context_length_exceeded"}`
			rec, upstream, _ := m01Serve(t, route.path, route.input, false, m01JSONReply(502, ordinary), m01JSONReply(502, ordinary))
			require.Equal(t, 502, rec.Code, rec.Body.String())
			require.NotContains(t, rec.Body.String(), "context_length_exceeded")
			_, ids, _ := upstream.snapshot()
			require.Len(t, ids, 2)
			require.NotEqual(t, ids[0], ids[1])
			m01RequireAttribution(t, false)
		})
	}
}
