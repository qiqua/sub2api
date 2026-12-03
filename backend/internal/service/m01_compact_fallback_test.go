//go:build unit

package service

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Use the production guard and inspect the final request that actually leaves it.
func TestM01CompactContextFallbackDispatch(t *testing.T) {
	const primary, compact = "gpt-5.2", "gpt-5.4"
	const rejection = `{"error":{"code":"context_length_exceeded","message":"private provider detail"}}`
	for _, driver := range []string{"standard", "passthrough"} {
		for _, scenario := range []string{"distinct model succeeds", "second rejection", "fallback held", "lookup fails after first send", "heartbeat committed", "same model", "BPS target", "global target outside account mapping", "short read", "only echoed in input", "ineligible status with error-shaped body"} {
			t.Run(driver+"/"+scenario, func(t *testing.T) {
				account, proxy := compactFallbackManagedProxyAccount()
				account.Extra = map[string]any{"openai_passthrough": driver == "passthrough"}
				fallback := compact
				if scenario == "same model" {
					fallback = primary
				}
				account.Credentials["compact_model_mapping"] = map[string]any{primary: fallback}
				if scenario == "BPS target" {
					account.Extra[excelIntent] = true
					account.Extra["openai_excel_bps_models"] = []string{compact}
				}
				if scenario == "global target outside account mapping" {
					delete(account.Credentials, "compact_model_mapping")
					account.Credentials["model_mapping"] = map[string]any{primary: primary}
					account.Extra["openai_passthrough_model_filter"] = true
				}
				repo := &qualityHTTPAccounts{account: account}
				if scenario == "fallback held" {
					repo.heldModel = compact
				}
				var models []string
				wire := qualityProbeWire(func(req *http.Request, proxyURL string, id int64, _ int) (*http.Response, error) {
					require.Equal(t, account.ID, id)
					require.Equal(t, proxy.URL(), proxyURL)
					require.Equal(t, "/backend-api/codex/responses", req.URL.Path)
					body, err := io.ReadAll(req.Body)
					require.NoError(t, err)
					require.True(t, HasCompactionTriggerInInput(body))
					models = append(models, gjson.GetBytes(body, "model").Str)
					require.NotNil(t, req.GetBody)
					replay, err := req.GetBody()
					require.NoError(t, err)
					copyBody, err := io.ReadAll(replay)
					_ = replay.Close()
					require.NoError(t, err)
					require.Equal(t, body, copyBody)
					payload, status := rejection, 502
					if scenario == "only echoed in input" {
						payload = `{"error":{"message":"gateway unavailable"},"input":"context_length_exceeded"}`
					}
					if scenario == "ineligible status with error-shaped body" {
						status = http.StatusServiceUnavailable
						payload = `{"type":"error","error":{"code":"context_length_exceeded"}}`
					}
					if scenario == "lookup fails after first send" {
						repo.readErr = errors.New("lookup unavailable")
					}
					if len(models) == 2 && scenario == "distinct model succeeds" {
						payload, status = `{"id":"resp_compact","status":"completed","model":"gpt-5.4","output":[],"usage":{"input_tokens":1,"output_tokens":1}}`, 200
					}
					resp := &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(payload)), ContentLength: int64(len(payload))}
					if scenario == "short read" {
						resp.ContentLength++
					}
					return resp, nil
				})
				svc := qualityHTTPGateway(repo, wire)
				svc.cfg.Gateway.OpenAICompactModel = compact
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				body := []byte(`{"model":"` + primary + `","stream":false,"instructions":"compact","input":[{"type":"compaction_trigger"}]}`)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
				group := int64(23)
				c.Set("api_key", &APIKey{ID: 3, GroupID: &group, Group: &Group{ID: group, Platform: PlatformOpenAI}})
				MarkOpenAINativeCompactionV2(c)
				if scenario == "heartbeat committed" {
					c.Header("Content-Type", "text/event-stream")
					_, err := io.WriteString(c.Writer, ": ping\n\n")
					require.NoError(t, err)
					c.Writer.Flush()
				}
				_, err := svc.Forward(c.Request.Context(), c, account, body)
				want := []string{primary}
				if scenario == "distinct model succeeds" || scenario == "second rejection" {
					want = append(want, compact)
				}
				require.Equal(t, want, models)
				switch scenario {
				case "distinct model succeeds":
					require.NoError(t, err)
					require.Equal(t, "resp_compact", gjson.Get(rec.Body.String(), "id").Str)
				case "short read", "only echoed in input", "ineligible status with error-shaped body":
					require.Error(t, err)
					require.NotErrorIs(t, err, ErrUpstreamContextRejection)
				default:
					require.ErrorIs(t, err, ErrUpstreamContextRejection)
					require.NotContains(t, rec.Body.String(), "private provider detail")
					if scenario == "heartbeat committed" {
						require.Equal(t, 200, rec.Code)
						require.Contains(t, rec.Body.String(), "event: response.failed")
					} else {
						require.Equal(t, 400, rec.Code)
						require.Equal(t, "context_length_exceeded", gjson.Get(rec.Body.String(), "error.code").Str)
					}
				}
			})
		}
	}
}
