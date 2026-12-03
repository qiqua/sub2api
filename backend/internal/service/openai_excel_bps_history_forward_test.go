package service

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service/basispoints"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Exercise the public HTTP representation on both turns. Only the provider is scripted.
func TestExcelBPSHistoryHTTPRoundTrip(t *testing.T) {
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aX1sAAAAASUVORK5CYII="
	const format = `{"format":{"type":"json_schema","name":"reading","strict":true,"schema":{"type":"object","properties":{"value":{"type":"integer"}},"required":["value"],"additionalProperties":false}}}`
	const nativeCall = `{"type":"function_call","id":"fc_native","call_id":"call_read","name":"run_officejs","arguments":"{\"summary\":\"Read cell\",\"code\":\"{\\\"name\\\":\\\"read_cell\\\",\\\"arguments\\\":{\\\"cell\\\":\\\"A1\\\"}}\",\"extended_summary\":\"\",\"destructive\":false,\"references\":[]}","status":"completed"}`
	for _, tc := range []struct {
		name, path string
		allowImage bool
	}{
		{"structured", "/v1/responses", true},
		{"invalid schema result", "/v1/responses", true},
		{"compact", "/v1/responses/compact", true},
		{"denied", "/v1/responses", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, account, _, _, provider := excelTestGateway(t)
			account.Extra["openai_excel_bps_image"] = tc.allowImage
			type exchange struct{ target, body string }
			observed := make(chan exchange, 8)
			provider.send = func(req *http.Request) (*http.Response, error) {
				raw, err := io.ReadAll(req.Body)
				if err != nil {
					return nil, err
				}
				observed <- exchange{req.URL.String(), string(raw)}
				if req.URL.String() == basispoints.AttachmentsURL {
					return excelTestResponse(200, `{"openai_file_id":"file-cell"}`), nil
				}
				output := nativeCall
				if provider.calls > 1 {
					output = `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"{\"value\":17}"}]}`
					switch tc.name {
					case "compact":
						output = `{"type":"compaction","encrypted_content":"window-state"}`
					case "invalid schema result":
						output = `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"{\"value\":\"invalid-reading\"}"}]}`
					}
				}
				return excelTestResponse(200, `data: {"type":"response.completed","response":{"id":"resp_cell","status":"completed","output":[`+output+`]}}`+"\n\n"), nil
			}

			router := gin.New()
			handle := func(c *gin.Context) {
				c.Set("api_key", &APIKey{ID: 42})
				SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
				raw, err := io.ReadAll(c.Request.Body)
				if err != nil {
					c.Status(http.StatusBadRequest)
					return
				}
				_, _ = svc.Forward(c.Request.Context(), c, account, raw)
			}
			router.POST("/v1/responses", handle)
			router.POST("/v1/responses/compact", handle)
			server := httptest.NewServer(router)
			defer server.Close()
			thread := uuid.NewString()
			post := func(path, body string, status int) gjson.Result {
				t.Helper()
				req, err := http.NewRequest(http.MethodPost, server.URL+path, strings.NewReader(body))
				require.NoError(t, err)
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Thread-Id", thread)
				resp, err := server.Client().Do(req)
				require.NoError(t, err)
				defer func() { _ = resp.Body.Close() }()
				raw, err := io.ReadAll(resp.Body)
				require.NoError(t, err)
				require.Equal(t, status, resp.StatusCode, "%s", raw)
				require.True(t, json.Valid(raw))
				return gjson.ParseBytes(raw)
			}
			first := post("/v1/responses", `{"model":"gpt-6-astra","input":"Read A1","tools":[{"type":"function","name":"read_cell","parameters":{"type":"object","properties":{"cell":{"type":"string"}},"required":["cell"]}}]}`, 200)
			call := first.Get("output.0")
			require.Equal(t, "read_cell", call.Get("name").String())
			require.JSONEq(t, `{"cell":"A1"}`, call.Get("arguments").String())
			require.Len(t, observed, 1)
			require.Equal(t, basispoints.ResponsesURL, (<-observed).target)
			id := call.Get("call_id")
			require.Equal(t, "call_read", id.String())
			history := `[{"role":"user","content":"Read A1"},` + call.Raw + `,{"type":"function_call_output","call_id":` + id.Raw + `,"output":[{"type":"input_text","text":"{\"value\":17}"},{"type":"input_image","file_id":"file-result","detail":"original"}]},{"role":"user","content":[{"type":"input_text","text":"Compare this cell"},{"type":"input_image","image_url":"data:image/png;base64,` + png + `"}]}]`
			body := `{"model":"gpt-6-astra","text":` + format + `,"input":` + history + `}`
			if !tc.allowImage {
				denied := post(tc.path, body, 403)
				require.Equal(t, "basispoints_image_disabled", denied.Get("error.code").String())
				require.Empty(t, observed)
				return
			}
			if tc.name == "invalid schema result" {
				rejected := post(tc.path, body, 502)
				require.True(t, rejected.Get("error").IsObject())
				require.NotContains(t, rejected.Raw, "invalid-reading")
				require.Len(t, observed, 2)
				require.Equal(t, basispoints.AttachmentsURL, (<-observed).target)
				require.Equal(t, basispoints.ResponsesURL, (<-observed).target)
				return
			}
			second := post(tc.path, body, 200)
			require.Len(t, observed, 2)
			upload, forward := <-observed, <-observed
			require.Equal(t, basispoints.AttachmentsURL, upload.target)
			require.Contains(t, upload.body, "\x89PNG\r\n\x1a\n")
			require.Equal(t, basispoints.ResponsesURL, forward.target)
			require.NotContains(t, forward.body, "data:image")
			require.NotContains(t, forward.body, "file-preflight")
			wire := gjson.Parse(forward.body)
			require.False(t, wire.Get("text").Exists())
			items := wire.Get("input").Array()
			end := len(items)
			if tc.name == "compact" {
				require.NotEmpty(t, items)
				require.Equal(t, "compaction_trigger", items[end-1].Get("type").String())
				require.NotContains(t, forward.body, "structured final answer")
				require.Equal(t, "window-state", second.Get("output.0.encrypted_content").String())
				end--
			} else {
				require.Contains(t, forward.body, "structured final answer")
				require.Equal(t, "json_schema", second.Get("text.format.type").String())
				require.JSONEq(t, `{"value":17}`, second.Get("output.0.content.0.text").String())
			}
			require.GreaterOrEqual(t, end, 4)
			replayed, result, screenshot, question := items[end-4], items[end-3], items[end-2], items[end-1]
			require.Equal(t, "run_officejs", replayed.Get("name").String())
			require.Equal(t, id.String(), replayed.Get("call_id").String())
			require.JSONEq(t, gjson.Parse(nativeCall).Get("arguments").String(), replayed.Get("arguments").String())
			require.Equal(t, "function_call_output", result.Get("type").String())
			require.Equal(t, id.String(), result.Get("call_id").String())
			require.JSONEq(t, `{"value":17}`, result.Get("output.0.text").String())
			require.Equal(t, "user", screenshot.Get("role").String())
			require.Contains(t, screenshot.Get("content.1.text").String(), id.String())
			require.JSONEq(t, `{"type":"input_image","file_id":"file-result"}`, screenshot.Get("content.2").Raw)
			require.Equal(t, "Compare this cell", question.Get("content.0.text").String())
			require.JSONEq(t, `{"type":"input_image","file_id":"file-cell"}`, question.Get("content.1").Raw)
		})
	}
}
