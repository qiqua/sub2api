package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service/basispoints"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type excelTestGrant struct {
	grant               ExcelRouteGrant
	ready               bool
	err                 error
	rejected, forbidden int
}

func (a *excelTestGrant) RouteReady(context.Context, *Account, string, string) (bool, error) {
	return a.ready, a.err
}
func (a *excelTestGrant) Resolve(context.Context, *Account, string, string) (*ExcelRouteGrant, error) {
	g := a.grant
	return &g, a.err
}
func (a *excelTestGrant) Reject(_ context.Context, id, version int64) error {
	if id != 24 || version != a.grant.Version {
		return errors.New("incorrect grant rejection")
	}
	a.rejected++
	return nil
}
func (a *excelTestGrant) Forbidden(_ context.Context, id, version int64, fence, model string) error {
	if id != 24 || version != a.grant.Version || fence != a.grant.Fence || model != "gpt-6-astra" {
		return errors.New("incorrect permission fence or denied model")
	}
	a.forbidden++
	return nil
}

type excelTestRoute struct {
	AccountRepository
	cooldown string
	denied   bool
}

func (r *excelTestRoute) AccountQualityHeld(context.Context, int64, int64, string) (bool, error) {
	return r.denied, nil
}
func (r *excelTestRoute) SetModelRateLimit(_ context.Context, _ int64, key string, _ time.Time, _ ...string) error {
	r.cooldown = key
	return nil
}

type excelTestHTTP struct {
	HTTPUpstream
	send  func(*http.Request) (*http.Response, error)
	calls int
}

func (h *excelTestHTTP) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	h.calls++
	return h.send(req)
}

func excelTestResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}
func excelTestGateway(t *testing.T) (*OpenAIGatewayService, *Account, *excelTestGrant, *excelTestRoute, *excelTestHTTP) {
	t.Helper()
	pool := bpsTestPool(t, "fixed", 7)
	account := pool.account
	account.Platform = PlatformOpenAI
	account.Type = AccountTypeOAuth
	account.Credentials = map[string]any{"access_token": "unrelated-codex-bearer", "chatgpt_account_id": "workspace-a", "chatgpt_user_id": "user-a", "plan_type": "plus"}
	account.Extra = map[string]any{excelIntent: true, "openai_excel_bps_all_models": true}
	a := &excelTestGrant{grant: ExcelRouteGrant{AccessToken: "excel-only", AccountID: "workspace-a", UserID: "user-a", Version: 7, Fence: "policy-epoch"}, ready: true}
	h := &excelTestHTTP{}
	r := &excelTestRoute{}
	return &OpenAIGatewayService{httpUpstream: h, accountRepo: r, excelAuthorization: a, excelExits: pool.pool}, account, a, r, h
}
func excelTestContext(path string) (*gin.Context, *httptest.ResponseRecorder) {
	r := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(r)
	c.Request = httptest.NewRequest(http.MethodPost, path, nil)
	c.Set("api_key", &APIKey{ID: 42})
	SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
	c.Request.Header.Set("Authorization", "Bearer unrelated-caller")
	c.Request.Header.Set("Cookie", "ticket=secret")
	c.Request.Header.Set("OpenAI-Beta", "secret")
	c.Request.Header.Set("Thread-Id", "test-thread")
	return c, r
}

func TestExcelBPSForwardAuthorizedTwoTurns(t *testing.T) {
	s, account, _, _, upstream := excelTestGateway(t)
	const call = `{"type":"function_call","id":"fc_1","call_id":"call_1","name":"lookup","arguments":"{}"}`
	upstream.send = func(req *http.Request) (*http.Response, error) {
		require.Equal(t, basispoints.ResponsesURL, req.URL.String())
		require.Nil(t, req.GetBody)
		require.True(t, HTTPUpstreamRedirectsDisabled(req.Context()))
		require.Equal(t, "Bearer excel-only", req.Header.Get("Authorization"))
		require.Equal(t, "workspace-a", req.Header.Get("ChatGPT-Account-Id"))
		for _, h := range []string{"Cookie", "OpenAI-Beta", "Thread-Id", "X-Openai-Internal-Basispoints-Client-Product", "Origin"} {
			require.Empty(t, req.Header.Get(h))
		}
		body, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		require.True(t, gjson.GetBytes(body, "stream").Bool())
		require.Equal(t, "gpt-6-astra", gjson.GetBytes(body, "model").String())
		output := "[" + call + "]"
		if upstream.calls == 2 {
			require.Contains(t, string(body), "run_officejs")
			require.Contains(t, string(body), "known-result")
			output = `[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"done"}]}]`
		}
		return excelTestResponse(200, fmt.Sprintf("data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_%d\",\"status\":\"completed\",\"model\":\"gpt-6-astra\",\"output\":%s,\"usage\":{\"input_tokens\":13,\"output_tokens\":2}}}\n\n", upstream.calls, output)), nil
	}
	c, r := excelTestContext("/v1/responses")
	result, err := s.Forward(context.Background(), c, account, []byte(`{"model":"gpt-6-astra","input":"first","tools":[{"type":"function","name":"lookup","parameters":{"type":"object"}}]}`))
	require.NoError(t, err)
	require.Equal(t, 13, result.Usage.InputTokens)
	require.Equal(t, "call_1", gjson.Get(r.Body.String(), "output.0.call_id").String())
	c, r = excelTestContext("/v1/responses")
	result, err = s.Forward(context.Background(), c, account, []byte(`{"model":"gpt-6-astra","input":[{"role":"user","content":"first"},`+call+`,{"type":"function_call_output","call_id":"call_1","output":"known-result"}]}`))
	require.NoError(t, err)
	require.Equal(t, 200, r.Code)
	require.Equal(t, 2, upstream.calls)
	require.Equal(t, excelBPSResponsesPath, result.UpstreamEndpoint)
}

func TestExcelBPSForwardTerminalDenials(t *testing.T) {
	for _, tc := range []struct {
		status         int
		code           string
		reject, forbid int
		limited        bool
	}{{401, "token_expired", 1, 0, false}, {403, "insufficient_scope", 0, 1, false}, {403, "model_not_allowed", 0, 0, true}, {429, "rate_limit_exceeded", 0, 0, true}, {403, "", 0, 0, false}} {
		t.Run(fmt.Sprintf("%d_%s", tc.status, tc.code), func(t *testing.T) {
			s, account, auth, route, h := excelTestGateway(t)
			h.send = func(*http.Request) (*http.Response, error) {
				return excelTestResponse(tc.status, `{"error":{"code":"`+tc.code+`","message":"secret-provider-detail"}}`), nil
			}
			c, r := excelTestContext("/v1/responses")
			result, err := s.Forward(context.Background(), c, account, []byte(`{"model":"gpt-6-astra","input":"first"}`))
			var retry *UpstreamFailoverError
			require.Error(t, err)
			require.False(t, errors.As(err, &retry))
			require.Nil(t, result)
			require.Equal(t, 1, h.calls)
			require.Equal(t, tc.status, r.Code)
			require.NotContains(t, r.Body.String(), "secret-provider-detail")
			require.Equal(t, tc.reject, auth.rejected)
			require.Equal(t, tc.forbid, auth.forbidden)
			require.Equal(t, tc.limited, route.cooldown != "")
		})
	}
}

func TestExcelBPSForwardDenialRecordsMappedModel(t *testing.T) {
	s, account, auth, _, h := excelTestGateway(t)
	account.Credentials["model_mapping"] = map[string]any{"public-astra": "gpt-6-astra"}
	h.send = func(req *http.Request) (*http.Response, error) {
		raw, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		require.Equal(t, "gpt-6-astra", gjson.GetBytes(raw, "model").String())
		return excelTestResponse(403, `{"error":{"code":"permission_denied"}}`), nil
	}
	c, r := excelTestContext("/v1/responses")
	_, err := s.Forward(context.Background(), c, account, []byte(`{"model":"public-astra","input":"first"}`))
	require.Error(t, err)
	require.Equal(t, 403, r.Code)
	require.Equal(t, 1, h.calls)
	require.Equal(t, 1, auth.forbidden)
}

func TestExcelBPSForwardPermissionAndProbeGuards(t *testing.T) {
	s, a, auth, route, h := excelTestGateway(t)
	c, _ := excelTestContext("/v1/responses")
	body := []byte(`{"model":"gpt-6-astra","input":"hello"}`)
	_, handled, err := s.tryExcelBPS(withAccountQualityProbeRun(context.Background(), &AccountQualityRun{ID: 1, PlanID: 45}), c, a, body, "gpt-6-astra", false, time.Now())
	require.NoError(t, err)
	require.False(t, handled)
	SetOpenAIClientTransport(c, OpenAIClientTransportWS)
	_, handled, err = s.tryExcelBPS(context.Background(), c, a, body, "gpt-6-astra", false, time.Now())
	require.NoError(t, err)
	require.False(t, handled)
	SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
	auth.ready = false
	_, handled, err = s.tryExcelBPS(context.Background(), c, a, body, "gpt-6-astra", false, time.Now())
	require.NoError(t, err)
	require.False(t, handled)
	auth.ready = true
	route.denied = true
	_, handled, err = s.tryExcelBPS(context.Background(), c, a, body, "gpt-6-astra", false, time.Now())
	require.Error(t, err)
	require.True(t, handled)
	require.Zero(t, h.calls)
}

func TestExcelBPSCompactRequiresUpstreamState(t *testing.T) {
	for _, tc := range []struct {
		output string
		ok     bool
	}{{`[{"type":"compaction","encrypted_content":"state"}]`, true}, {`[]`, false}} {
		s, a, _, _, h := excelTestGateway(t)
		c, r := excelTestContext("/v1/responses/compact")
		h.send = func(req *http.Request) (*http.Response, error) {
			body, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			require.Contains(t, string(body), `"type":"compaction_trigger"`)
			return excelTestResponse(200, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"r1\",\"status\":\"completed\",\"output\":"+tc.output+",\"usage\":{\"input_tokens\":11}}}\n\n"), nil
		}
		result, err := s.Forward(context.Background(), c, a, []byte(`{"model":"gpt-6-astra","input":"first"}`))
		if tc.ok {
			require.NoError(t, err)
			require.Contains(t, r.Body.String(), "encrypted_content")
		} else {
			require.Error(t, err)
			require.Equal(t, 502, r.Code)
		}
		require.NotNil(t, result)
		require.Equal(t, 11, result.Usage.InputTokens)
		require.Equal(t, 1, h.calls)
	}
}

func TestExcelBPSProbeRequiresSameModelCompletion(t *testing.T) {
	const model = "gpt-6-astra"
	const completion = `data: {"type":"response.completed","response":{"id":"r","status":"completed","model":"gpt-6-astra","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"NONCE"}]}]}}` + "\n\n"
	for _, tc := range []struct {
		name, body string
		status     int
		ok         bool
	}{
		{"completed", completion, 200, true},
		{"catalogue", `{"allowed":true,"model_catalog":{"models":[{"id":"gpt-6-astra"}]}}`, 200, false},
		{"foreign model", strings.Replace(completion, model, "gpt-other", 1), 200, false},
		{"missing model", strings.Replace(completion, `"model":"gpt-6-astra",`, "", 1), 200, false},
		{"foreign model on creation", `data: {"type":"response.created","response":{"model":"other"}}` + "\n\n" + completion, 200, false},
		{"event mismatch", "event: error\n" + completion, 200, false},
		{"explicit error", strings.Replace(completion, `"id":"r"`, `"id":"r","error":{"code":"failed"}`, 1), 200, false},
		{"oversized", completion + ":" + strings.Repeat("x", 2<<20), 200, false},
		{"wrong text", strings.Replace(completion, "NONCE", "old answer", 1), 200, false},
		{"partial", `data: {"type":"response.output_text.delta","delta":"NONCE"}` + "\n\n", 200, false},
		{"failed then completed", `data: {"type":"response.failed"}` + "\n\n" + completion, 200, false},
		{"error after completion", completion + `data: {"type":"error"}` + "\n\n", 200, false},
		{"truncated completion", strings.TrimSpace(completion), 200, false},
		{"duplicate completion", completion + completion, 200, false},
		{"incomplete message", strings.Replace(completion, `"role":"assistant"`, `"role":"assistant","status":"incomplete"`, 1), 200, false},
		{"permission denied", completion, 403, false},
		{"ambiguous write", "", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, a, auth, _, h := excelTestGateway(t)
			exit, err := s.excelExits.Acquire(context.Background(), a)
			require.NoError(t, err)
			defer exit.Release()
			h.send = func(req *http.Request) (*http.Response, error) {
				require.Equal(t, http.MethodPost, req.Method)
				require.Equal(t, basispoints.ResponsesURL, req.URL.String())
				require.Nil(t, req.GetBody)
				pinned, ok := BPSPinnedExit(req.Context(), a.ID)
				require.True(t, ok)
				require.Same(t, exit, pinned)
				require.Equal(t, "Bearer excel-only", req.Header.Get("Authorization"))
				require.True(t, HTTPUpstreamRedirectsDisabled(req.Context()))
				raw, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				require.Equal(t, model, gjson.GetBytes(raw, "model").String())
				require.True(t, gjson.GetBytes(raw, "stream").Bool())
				require.False(t, gjson.GetBytes(raw, "store").Bool())
				messages := gjson.GetBytes(raw, "input").Array()
				require.NotEmpty(t, messages)
				prompt := messages[len(messages)-1].Get("content.0.text").String()
				nonce, ok := strings.CutPrefix(prompt, "Reply with exactly this nonce and nothing else: ")
				require.True(t, ok)
				require.NotEmpty(t, nonce)
				if tc.status == 0 {
					return nil, io.ErrUnexpectedEOF
				}
				return excelTestResponse(tc.status, strings.ReplaceAll(tc.body, "NONCE", nonce)), nil
			}
			err = s.ProbeExcel(exit.Context(context.Background()), a, auth.grant, model)
			require.Equal(t, tc.ok, err == nil)
			require.Equal(t, 1, h.calls)
			require.Zero(t, auth.rejected+auth.forbidden)
		})
	}
}
