package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const excelCorrectionBody = `{"model":"gpt-6-astra","input":"review fixture","reasoning":{"effort":"high"},"tools":[{"type":"custom","name":"review"}]}`

func excelCorrectionEvent(id, marker string, usage string) string {
	return fmt.Sprintf("data: {\"type\":\"response.completed\",\"response\":{\"id\":\"r_%s\",\"status\":\"completed\",\"output\":[{\"type\":\"function_call\",\"id\":\"fc_%s\",\"call_id\":\"call_%s\",\"name\":\"run_officejs\",\"status\":\"completed\",\"arguments\":{\"summary\":%q,\"code\":\"fixture text\",\"extended_summary\":\"{}\",\"destructive\":false,\"references\":[]}}],\"usage\":%s}}\n\n", id, id, id, marker, usage)
}

func TestExcelBPSCorrectionWireAndBilledUsage(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		status, wantStatus, output int
		tail                       string
	}{
		{"success", 200, 200, 5, excelCorrectionEvent("fixed", "codex2api.custom/review", `{"output_tokens":3}`)},
		{"truncated", 200, 502, 3, ""}, {"denied", 403, 403, 2, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, a, _, _, h := excelTestGateway(t)
			var bodies [][]byte
			h.send = func(req *http.Request) (*http.Response, error) {
				raw, err := io.ReadAll(req.Body)
				if err != nil {
					return nil, err
				}
				bodies = append(bodies, raw)
				if len(bodies) == 1 {
					return excelTestResponse(200, `data: {"type":"response.in_progress","usage":{"input_tokens":11}}`+"\n\n"+excelCorrectionEvent("bad", "Review", `{"output_tokens":2}`)), nil
				}
				if len(bodies) > 2 {
					return nil, fmt.Errorf("unexpected generation")
				}
				if tc.status != 200 {
					return excelTestResponse(tc.status, `{"error":{"code":"forbidden"}}`), nil
				}
				return excelTestResponse(200, `data: {"type":"response.in_progress","response":{"usage":{"input_tokens":7,"output_tokens":1}}}`+"\n\n"+tc.tail), nil
			}
			c, r := excelTestContext("/v1/responses")
			result, err := s.Forward(c.Request.Context(), c, a, []byte(excelCorrectionBody))
			if tc.wantStatus == 200 {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
			require.Len(t, bodies, 2)
			require.Equal(t, tc.wantStatus, r.Code)
			require.NotNil(t, result)
			require.Equal(t, tc.output, result.Usage.OutputTokens)
			wantInput := 18
			if tc.status != 200 {
				wantInput = 11
			}
			require.Equal(t, wantInput, result.Usage.InputTokens)
			for _, field := range []string{"model", "reasoning_effort", "prompt_cache_key"} {
				require.Equal(t, gjson.GetBytes(bodies[0], field).Raw, gjson.GetBytes(bodies[1], field).Raw)
			}
			require.NotEqual(t, bodies[0], bodies[1])
			require.Contains(t, string(bodies[1]), `\"executed\":false`)
			require.Contains(t, string(bodies[1]), `"call_id":"call_bad"`)
			if tc.wantStatus == 200 {
				require.Equal(t, "fixture text", gjson.Get(r.Body.String(), "output.0.input").String())
				require.Equal(t, int64(18), gjson.Get(r.Body.String(), "usage.input_tokens").Int())
			}
		})
	}
}

func TestExcelBPSCorrectionCancellationKeepsBothPhases(t *testing.T) {
	s, a, _, _, h := excelTestGateway(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h.send = func(req *http.Request) (*http.Response, error) {
		if h.calls == 1 {
			return excelTestResponse(200, excelCorrectionEvent("bad", "Review", `{"input_tokens":8}`)), nil
		}
		// A second Read means the preceding complete SSE frame has been parsed.
		r := excelTestResponse(200, "")
		r.Body = io.NopCloser(io.MultiReader(strings.NewReader(`data: {"type":"response.in_progress","usage":{"input_tokens":2}}`+"\n\n"), excelCancelReader{cancel}))
		return r, nil
	}
	c, _ := excelTestContext("/v1/responses")
	result, err := s.Forward(ctx, c, a, []byte(excelCorrectionBody))
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 2, h.calls)
	require.NotNil(t, result)
	require.True(t, result.ClientDisconnect)
	require.Equal(t, 10, result.Usage.InputTokens)
}

type excelCancelReader struct{ cancel context.CancelFunc }

func (r excelCancelReader) Read([]byte) (int, error) { r.cancel(); return 0, context.Canceled }

func TestExcelBPSCorrectionStopsAtUnsafeBoundaries(t *testing.T) {
	completed := excelCorrectionEvent("bad", "Review", `{"input_tokens":8}`)
	for _, tc := range []struct{ name, body, stream string }{
		{"visible text", strings.Replace(excelCorrectionBody, `"input"`, `"stream":true,"input"`, 1), "data: {\"type\":\"response.output_text.delta\",\"delta\":\"already sent\"}\n\n" + completed},
		{"incomplete item", excelCorrectionBody, strings.Replace(completed, `"status":"completed","arguments"`, `"status":"in_progress","arguments"`, 1)},
		{"terminal mismatch", excelCorrectionBody, strings.Replace(completed, `"status":"completed"`, `"status":"incomplete"`, 1)},
		{"no declared tools", `{"model":"gpt-6-astra","input":"check fixture"}`, completed},
		{"tools disabled", strings.Replace(excelCorrectionBody, `"tools"`, `"tool_choice":"none","tools"`, 1), completed},
		{"refusal", excelCorrectionBody, strings.Replace(completed, `"output":[`, `"output":[{"type":"message","role":"assistant","content":[{"type":"refusal","refusal":"declined"}]},`, 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, a, _, _, h := excelTestGateway(t)
			h.send = func(*http.Request) (*http.Response, error) {
				if h.calls != 1 {
					return nil, fmt.Errorf("unexpected correction")
				}
				return excelTestResponse(200, tc.stream), nil
			}
			c, r := excelTestContext("/v1/responses")
			c.Request.Header.Set("Thread-Id", t.Name())
			result, err := s.Forward(c.Request.Context(), c, a, []byte(tc.body))
			require.Error(t, err)
			require.Equal(t, 1, h.calls)
			require.NotNil(t, result)
			require.Equal(t, 8, result.Usage.InputTokens)
			require.NotContains(t, r.Body.String(), `"type":"custom_tool_call"`)
		})
	}
}

func TestExcelBPSUnknownCorrectionUsesRejectedCall(t *testing.T) {
	s, account, _, _, upstream := excelTestGateway(t)
	const request = `{"model":"gpt-6-astra","input":"inspect fixture","tools":[{"type":"function","name":"inspect","parameters":{"type":"object"}}]}`
	var continuation []byte
	upstream.send = func(req *http.Request) (*http.Response, error) {
		if upstream.calls == 1 {
			return excelTestResponse(200, `data: {"type":"response.completed","response":{"id":"initial","status":"completed","output":[{"type":"function_call","id":"fc_bad","call_id":"call_bad","name":"run_officejs","arguments":{"code":"{\"name\":\"unknown_tool\",\"arguments\":{}}"}}],"usage":{"input_tokens":6}}}`+"\n\n"), nil
		}
		var err error
		continuation, err = io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		return excelTestResponse(200, `data: {"type":"response.completed","response":{"id":"corrected","status":"completed","output":[{"type":"function_call","id":"fc_ok","call_id":"call_ok","name":"run_officejs","arguments":{"code":"{\"name\":\"inspect\",\"arguments\":{}}"}}],"usage":{"input_tokens":4}}}`+"\n\n"), nil
	}
	c, r := excelTestContext("/v1/responses")
	result, err := s.Forward(c.Request.Context(), c, account, []byte(request))
	require.NoError(t, err)
	require.Equal(t, 2, upstream.calls)
	require.Equal(t, 10, result.Usage.InputTokens)
	feedback := gjson.GetBytes(continuation, `input.#(type=="function_call_output")`)
	require.Equal(t, "call_bad", feedback.Get("call_id").String())
	require.Equal(t, `false`, gjson.Get(feedback.Get("output").String(), "executed").Raw)
	require.Equal(t, "unknown_client_tool", gjson.Get(feedback.Get("output").String(), "error.code").String())
	require.Equal(t, "inspect", gjson.Get(r.Body.String(), "output.0.name").String())
	require.Equal(t, "initial", result.ResponseID)
}
