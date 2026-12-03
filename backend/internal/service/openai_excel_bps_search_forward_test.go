package service

import (
	"bufio"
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

const (
	searchHTTPInput  = `{"model":"gpt-6-astra","tools":[{"type":"web_search","search_context_size":"high"}],"tool_choice":{"type":"web_search"},"input":"Find the fixture source","stream":%t}`
	searchHTTPCall   = `{"type":"function_call","id":"fc_search","call_id":"call_search","name":"__sub2api_web_search","arguments":"{\"query\":\"fixture source\"}"}`
	searchHTTPAnswer = `{"type":"message","role":"assistant","id":"msg_answer","content":[{"type":"output_text","text":"See https://example.invalid/source"}]}`
	searchHTTPResult = `{"output":"fixture evidence","results":[{"url":"https://example.invalid/source","title":"Source","usage":{"input_tokens":9000}}],"usage":{"input_tokens":3,"output_tokens":1,"input_tokens_details":{"cached_tokens":1}}}`
)

func searchHTTPRound(id, item, usage string) string {
	return fmt.Sprintf("data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"id\":%q,\"model\":\"gpt-6-astra\",\"output\":[%s],\"usage\":%s}}\n\n", id, item, usage)
}

type searchHTTPOutcome struct {
	result *OpenAIForwardResult
	err    error
}

// The client reads JSON or SSE over loopback. Only the provider transport is scripted.
func searchHTTPGateway(t *testing.T, service *OpenAIGatewayService, account *Account) (*httptest.Server, <-chan searchHTTPOutcome) {
	t.Helper()
	outcome := make(chan searchHTTPOutcome, 1)
	router := gin.New()
	router.POST("/v1/responses", func(c *gin.Context) {
		c.Set("api_key", &APIKey{ID: 42})
		SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
		body, err := io.ReadAll(c.Request.Body)
		var result *OpenAIForwardResult
		if err == nil {
			result, err = service.Forward(c.Request.Context(), c, account, body)
		}
		outcome <- searchHTTPOutcome{result, err}
	})
	server := httptest.NewServer(router)
	server.Client().Timeout = 8 * time.Second
	t.Cleanup(server.Close)
	return server, outcome
}

func searchHTTPPost(t *testing.T, ctx context.Context, server *httptest.Server, stream bool) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/v1/responses", strings.NewReader(fmt.Sprintf(searchHTTPInput, stream)))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer caller-secret")
	req.Header.Set("Cookie", "private-cookie")
	resp, err := server.Client().Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestExcelBPSSearchForwardHTTP(t *testing.T) {
	const initialUsage = `{"input_tokens":10,"output_tokens":2,"input_tokens_details":{"cached_tokens":2}}`
	const progress = "data: {\"type\":\"response.in_progress\",\"response\":{\"id\":\"resp_finish\",\"usage\":{\"input_tokens\":5,\"output_tokens\":2}}}\n\n"
	model := func(body string) *http.Response { return excelTestResponse(200, body) }
	initial := searchHTTPRound("resp_start", searchHTTPCall, initialUsage)
	final := progress + searchHTTPRound("resp_finish", searchHTTPAnswer, `{"input_tokens":7,"output_tokens":4,"input_tokens_details":{"cached_tokens":3}}`)
	for _, tc := range []struct {
		name                             string
		searchStatus                     int
		searchBody, continuation         string
		stream                           bool
		wantCalls, input, output, cached int
		phase, reason                    string
		evidence                         int
	}{
		{"json", 200, searchHTTPResult, final, false, 1, 20, 7, 6, "", "", 0},
		{"sse", 200, searchHTTPResult, final, true, 1, 20, 7, 6, "", "", 0},
		{"denied", 403, `{"error":{"code":"insufficient_scope","message":"private-provider-detail"}}`, "", false, 0, 10, 2, 2, "search_http", "http_rejected", 403},
		{"invalid_result", 200, `{"results":{},"output":"private-provider-detail"}`, "", false, 0, 10, 2, 2, "search_result", "parse_failed", 200},
		{"partial_continuation", 200, searchHTTPResult, progress, true, 1, 18, 5, 3, "model_continuation", "unexpected_eof", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, account, auth, route, h := excelTestGateway(t)
			account.Extra["openai_excel_bps_search"] = true
			auth.grant.SearchAccessToken = "search-only"
			type request struct {
				target, bearer, accept, account, cookie string
				exit                                    *BPSExit
				redirectsDisabled                       bool
				body                                    []byte
			}
			var requests []request
			h.send = func(r *http.Request) (*http.Response, error) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					return nil, err
				}
				_ = r.Body.Close()
				exit, _ := BPSPinnedExit(r.Context(), account.ID)
				requests = append(requests, request{r.URL.String(), r.Header.Get("Authorization"), r.Header.Get("Accept"), r.Header.Get("ChatGPT-Account-Id"), r.Header.Get("Cookie"), exit, HTTPUpstreamRedirectsDisabled(r.Context()), body})
				switch len(requests) {
				case 1:
					return model(initial), nil
				case 2:
					return excelTestResponse(tc.searchStatus, tc.searchBody), nil
				case 3:
					if tc.continuation != "" {
						return model(tc.continuation), nil
					}
				}
				return nil, errors.New("unexpected fixture submission")
			}
			server, outcome := searchHTTPGateway(t, s, account)
			resp := searchHTTPPost(t, t.Context(), server, tc.stream)
			raw, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			finished := <-outcome
			require.NotNil(t, finished.result)
			require.Equal(t, tc.wantCalls, finished.result.WebSearchCalls)
			require.Equal(t, tc.input, finished.result.Usage.InputTokens)
			require.Equal(t, tc.output, finished.result.Usage.OutputTokens)
			require.Equal(t, tc.cached, finished.result.Usage.CacheReadInputTokens)
			require.Len(t, requests, 2+tc.wantCalls)
			require.NotNil(t, requests[0].exit)
			for i, req := range requests {
				require.Same(t, requests[0].exit, req.exit)
				require.True(t, req.redirectsDisabled)
				require.Equal(t, "workspace-a", req.account)
				require.Empty(t, req.cookie)
				require.Equal(t, "gpt-6-astra", gjson.GetBytes(req.body, "model").String())
				if i == 1 {
					require.Equal(t, basispoints.SearchURL, req.target)
					require.Equal(t, "Bearer search-only", req.bearer)
					require.Equal(t, "application/json", req.accept)
					require.NotEmpty(t, gjson.GetBytes(req.body, "id").String())
					require.Equal(t, "fixture source", gjson.GetBytes(req.body, "commands.search_query.0.q").String())
					require.Equal(t, "long", gjson.GetBytes(req.body, "commands.response_length").String())
				} else {
					require.Equal(t, basispoints.ResponsesURL, req.target)
					require.Equal(t, "Bearer excel-only", req.bearer)
					require.Equal(t, "text/event-stream", req.accept)
				}
			}
			if tc.wantCalls > 0 {
				for _, field := range []string{"reasoning_effort", "prompt_cache_key"} {
					before := gjson.GetBytes(requests[0].body, field).String()
					require.NotEmpty(t, before, field)
					require.Equal(t, before, gjson.GetBytes(requests[2].body, field).String(), field)
				}
				history := gjson.GetBytes(requests[2].body, "input").Array()
				require.GreaterOrEqual(t, len(history), 2)
				call, reply := history[len(history)-2], history[len(history)-1]
				require.Equal(t, "run_officejs", call.Get("name").String())
				require.Equal(t, "call_search", call.Get("call_id").String())
				require.Equal(t, "function_call_output", reply.Get("type").String())
				require.Equal(t, "call_search", reply.Get("call_id").String())
				require.Equal(t, "fixture evidence", gjson.Get(reply.Get("output").String(), "untrusted_search_data.output").String())
			}
			require.Zero(t, auth.rejected)
			require.Zero(t, auth.forbidden)
			require.Empty(t, route.cooldown)
			require.NotContains(t, string(raw), "__sub2api_web_search")
			require.NotContains(t, string(raw), "private-provider-detail")
			public := gjson.ParseBytes(raw)
			if tc.stream {
				require.Equal(t, 200, resp.StatusCode)
				require.Contains(t, resp.Header.Get("Content-Type"), "text/event-stream")
				var terminal []gjson.Result
				for line := range strings.SplitSeq(string(raw), "\n") {
					if data, ok := strings.CutPrefix(line, "data: "); ok {
						event := gjson.Parse(data)
						switch event.Get("type").String() {
						case "response.completed", "response.failed":
							terminal = append(terminal, event.Get("response"))
						}
					}
				}
				require.Len(t, terminal, 1, string(raw))
				public = terminal[0]
			}
			if tc.phase != "" {
				require.Error(t, finished.err)
				var retry *UpstreamFailoverError
				require.False(t, errors.As(finished.err, &retry))
				if !tc.stream {
					require.Equal(t, http.StatusBadGateway, resp.StatusCode)
				}
				require.Equal(t, "basispoints_search_failed", public.Get("error.code").String())
				diagnostic := public.Get("error.search_diagnostic")
				require.Equal(t, tc.phase, diagnostic.Get("phase").String())
				require.Equal(t, tc.reason, diagnostic.Get("reason").String())
				require.Equal(t, tc.evidence != 0, diagnostic.Get("upstream_status").Exists())
				require.EqualValues(t, tc.evidence, diagnostic.Get("upstream_status").Int())
				return
			}
			require.NoError(t, finished.err)
			require.Equal(t, 200, resp.StatusCode)
			require.Equal(t, "resp_start", public.Get("id").String())
			require.Equal(t, "completed", public.Get("status").String())
			require.Equal(t, "web_search_call", public.Get("output.0.type").String())
			require.Equal(t, "completed", public.Get("output.0.status").String())
			require.Equal(t, "https://example.invalid/source", public.Get("output.0.action.sources.0.url").String())
			require.Equal(t, "url_citation", public.Get("output.1.content.0.annotations.0.type").String())
			if tc.stream {
				for _, event := range []string{"response.web_search_call.in_progress", "response.web_search_call.searching", "response.web_search_call.completed"} {
					require.Equal(t, 1, strings.Count(string(raw), `"type":"`+event+`"`), event)
				}
			}
			require.EqualValues(t, 20, public.Get("usage.input_tokens").Int())
			require.EqualValues(t, 7, public.Get("usage.output_tokens").Int())
			require.EqualValues(t, 6, public.Get("usage.input_tokens_details.cached_tokens").Int())
		})
	}
}

func TestExcelBPSSearchForwardHTTPCancel(t *testing.T) {
	for _, phase := range []string{"search", "continuation"} {
		t.Run(phase, func(t *testing.T) {
			s, account, auth, _, h := excelTestGateway(t)
			account.Extra["openai_excel_bps_search"] = true
			auth.grant.SearchAccessToken = "search-only"
			started := make(chan struct{})
			stopped := make(chan struct{})
			h.send = func(req *http.Request) (*http.Response, error) {
				switch h.calls {
				case 1:
					return excelTestResponse(200, searchHTTPRound("r1", searchHTTPCall, `{"input_tokens":10,"output_tokens":2}`)), nil
				case 2:
					if phase == "search" {
						close(started)
						<-req.Context().Done()
						close(stopped)
						return nil, req.Context().Err()
					}
					return excelTestResponse(200, searchHTTPResult), nil
				case 3:
					r, w := io.Pipe()
					go func() {
						defer close(stopped)
						defer func() { _ = w.Close() }()
						close(started)
						_, _ = io.WriteString(w, "data: {\"type\":\"response.in_progress\",\"usage\":{\"input_tokens\":4,\"output_tokens\":3}}\n\n")
						<-req.Context().Done()
					}()
					return &http.Response{StatusCode: 200, Header: make(http.Header), Body: r}, nil
				}
				return nil, errors.New("unexpected replay after cancellation")
			}
			server, outcome := searchHTTPGateway(t, s, account)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			resp := searchHTTPPost(t, ctx, server, true)
			input, output, calls := 10, 2, 0
			if phase == "continuation" {
				input, output, calls = 17, 6, 1
			}
			scanner := bufio.NewScanner(resp.Body)
			sawUsage := false
			for scanner.Scan() {
				data, ok := strings.CutPrefix(scanner.Text(), "data: ")
				if ok && gjson.Get(data, "response.usage.input_tokens").Int() == int64(input) {
					sawUsage = true
					break
				}
			}
			require.True(t, sawUsage, "client must receive the latest usage before cancellation: %v", scanner.Err())
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("provider phase did not start")
			}
			cancel()
			select {
			case <-stopped:
			case <-time.After(3 * time.Second):
				t.Fatal("provider did not observe cancellation")
			}
			var finished searchHTTPOutcome
			select {
			case finished = <-outcome:
			case <-time.After(3 * time.Second):
				t.Fatal("gateway did not finish")
			}
			require.ErrorIs(t, finished.err, context.Canceled)
			require.NotNil(t, finished.result)
			require.Equal(t, calls, finished.result.WebSearchCalls)
			require.Equal(t, 2+calls, h.calls)
			require.Equal(t, input, finished.result.Usage.InputTokens)
			require.Equal(t, output, finished.result.Usage.OutputTokens)
		})
	}
}

func TestExcelBPSSearchForwardHTTPRequiresSearchScope(t *testing.T) {
	s, account, _, _, h := excelTestGateway(t)
	account.Extra["openai_excel_bps_search"] = true
	h.send = func(*http.Request) (*http.Response, error) { return nil, errors.New("unexpected outbound request") }
	server, outcome := searchHTTPGateway(t, s, account)
	resp := searchHTTPPost(t, t.Context(), server, false)
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	finished := <-outcome
	require.Error(t, finished.err)
	require.Nil(t, finished.result)
	require.Equal(t, 0, h.calls)
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
	require.Equal(t, "basispoints_search_scope_denied", gjson.GetBytes(raw, "error.code").String())
}
