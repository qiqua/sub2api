//go:build unit

package service

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestM01NativeMessagesStream(t *testing.T) {
	const start = "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":7}}}\n\n"
	const rejection = "event: error\ndata: {\"type\":\"error\",\"error\":{\"code\":\"context_length_exceeded\",\"message\":\"private-input-echo\"}}\n\n"
	const tail = "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	for _, driver := range []string{"anthropic_passthrough", "native_messages"} {
		for _, prefix := range []string{"", start} {
			state := "before_output"
			if prefix != "" {
				state = "after_output"
			}
			t.Run(driver+"/"+state, func(t *testing.T) {
				body := []byte(`{"model":"k3","stream":true,"max_tokens":32,"messages":[{"role":"user","content":"private-input-echo"}]}`)
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewReader(body))
				up := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(prefix + rejection + tail))}}
				cfg := rawChatCompletionsTestConfig()
				wantPath := "/v1/messages"
				var err error
				if driver == "native_messages" {
					wantPath = "/anthropic/v1/messages"
					svc := &OpenAIGatewayService{cfg: cfg, httpUpstream: up}
					_, err = svc.ForwardAsAnthropic(c.Request.Context(), c, nativeAnthropicTestAccount(), body, "", "")
				} else {
					a := &Account{ID: 1, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture"}, Extra: map[string]any{"anthropic_passthrough": true}}
					svc := &GatewayService{cfg: cfg, httpUpstream: up, rateLimitService: &RateLimitService{}, responseHeaderFilter: compileResponseHeaderFilter(cfg)}
					_, err = svc.Forward(c.Request.Context(), c, a, &ParsedRequest{Body: NewRequestBodyRef(body), Model: "k3", Stream: true})
				}
				require.Len(t, up.requests, 1)
				require.Equal(t, wantPath, up.lastReq.URL.Path)
				require.ErrorIs(t, err, ErrUpstreamContextRejection)
				wire := rec.Body.String()
				require.NotContains(t, wire, "private-input-echo")
				require.NotContains(t, wire, "message_stop")
				const envelope = `{"type":"error","error":{"type":"invalid_request_error","code":"context_length_exceeded","message":"Input exceeds the model context window. Shorten or compact the conversation and try again."}}`
				if prefix == "" {
					require.Equal(t, 400, rec.Code)
					require.Contains(t, rec.Result().Header.Get("Content-Type"), "application/json")
					require.JSONEq(t, envelope, wire)
				} else {
					require.Equal(t, 200, rec.Code)
					require.Contains(t, rec.Result().Header.Get("Content-Type"), "text/event-stream")
					frames := strings.Split(strings.TrimSuffix(wire, "\n\n"), "\n\n")
					require.Len(t, frames, 2)
					require.Equal(t, strings.TrimSuffix(start, "\n\n"), frames[0])
					lines := strings.Split(frames[1], "\n")
					require.Len(t, lines, 2)
					require.Equal(t, "event:error", strings.ReplaceAll(lines[0], " ", ""))
					require.True(t, strings.HasPrefix(lines[1], "data:"))
					require.JSONEq(t, envelope, strings.TrimPrefix(lines[1], "data:"))
				}
			})
		}
	}
}

// M01 takes precedence over error rules only for confirmed context rejections.
func TestM01OrdinaryFailedTerminalKeepsCompatPassthroughRule(t *testing.T) {
	for _, route := range []string{"/v1/chat/completions", "/v1/messages"} {
		t.Run(strings.TrimPrefix(route, "/v1/"), func(t *testing.T) {
			body := []byte(`{"model":"gpt-5.4","max_tokens":32,"messages":[{"role":"user","content":"hello"}]}`)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, route, bytes.NewReader(body))
			bindPassthroughRule(c, PlatformOpenAI, []string{"unsupported_field"}, 422)
			const failed = `data: {"type":"response.failed","response":{"status":"failed","error":{"type":"invalid_request_error","code":"invalid_request_error","message":"unsupported_field in request"}}}`
			up := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(failed + "\n\n"))}}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}
			forward := svc.ForwardAsChatCompletions
			if route == "/v1/messages" {
				forward = svc.ForwardAsAnthropic
			}
			_, err := forward(c.Request.Context(), c, rawChatCompletionsTestAccount(), body, "", "")
			require.Error(t, err)
			require.NotErrorIs(t, err, ErrUpstreamContextRejection)
			require.Equal(t, 422, rec.Code, "%v", err)
			require.Contains(t, rec.Body.String(), "unsupported_field in request")
		})
	}
}
