//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type qualityProbeRepo struct {
	AccountRepository
	account *Account
	held    bool
	owner   int64
}

func (r *qualityProbeRepo) GetByID(_ context.Context, id int64) (*Account, error) {
	if id != r.account.ID {
		return nil, errors.New("missing account")
	}
	return r.account, nil
}

func (r *qualityProbeRepo) AccountQualityHeld(_ context.Context, _, _ int64, _ string) (bool, error) {
	return r.held, nil
}

func (r *qualityProbeRepo) AccountQualityProbeAllowed(_ context.Context, accountID, planID, runID int64, requested, _ string) (bool, error) {
	return accountID == r.account.ID && requested == "alias" && runID == 1 && planID == r.owner, nil
}

type qualityProbeWire func(*http.Request, string, int64, int) (*http.Response, error)

func (f qualityProbeWire) Do(req *http.Request, proxy string, id int64, concurrency int) (*http.Response, error) {
	return f(req, proxy, id, concurrency)
}

func (f qualityProbeWire) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return f(req, proxy, id, concurrency)
}

func qualityProbeFixture(platform, kind string, wire qualityProbeWire) (*AccountTestService, *qualityProbeRepo) {
	r := &qualityProbeRepo{account: &Account{ID: 41, Concurrency: 2, Status: StatusActive, Schedulable: true, Platform: platform, Type: kind,
		Credentials: map[string]any{"api_key": "secret-key", "access_token": "secret-token", "model_mapping": map[string]any{"alias": "gpt-5.4"}}}}
	return &AccountTestService{accountRepo: r, cfg: &config.Config{}, httpUpstream: wire}, r
}

func qualityProbeResponse(status int, mime, body string) *http.Response {
	r := &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
	r.Header.Set("Content-Type", mime)
	return r
}

func qualityCompleted(answer string) string {
	b, _ := json.Marshal(answer)
	return fmt.Sprintf(`{"object":"response","status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%s}]}]}`, b)
}

func TestAccountQualityProbeNativeOAuthRound(t *testing.T) {
	answers := []string{"```text\n42\n```", " B ", "7"}
	var prompts []string
	s, _ := qualityProbeFixture(PlatformOpenAI, AccountTypeOAuth, func(req *http.Request, _ string, id int64, concurrency int) (*http.Response, error) {
		require.Equal(t, int64(41), id)
		require.Equal(t, 2, concurrency)
		require.Equal(t, chatgptCodexAPIURL, req.URL.String())
		require.Equal(t, "Bearer secret-token", req.Header.Get("Authorization"))
		require.True(t, HTTPUpstreamRedirectsDisabled(req.Context()))
		body, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		require.Equal(t, "gpt-5.4", gjson.GetBytes(body, "model").String())
		require.Equal(t, "true", gjson.GetBytes(body, "stream").Raw)
		require.Equal(t, "false", gjson.GetBytes(body, "store").Raw)
		prompt := gjson.GetBytes(body, "input.0.content.0.text").String()
		require.NotEmpty(t, prompt)
		require.NotContains(t, prompts, prompt)
		answer := answers[len(prompts)]
		prompts = append(prompts, prompt)
		return qualityProbeResponse(200, "text/event-stream", `data: {"type":"response.completed","response":`+qualityCompleted(answer)+"}\n\n"), nil
	})
	round := s.ProbeAccountQuality(context.Background(), 41, "alias", "quiz-v1")
	require.Equal(t, "openai_responses", round.Path)
	require.Equal(t, "gpt-5.4", round.ResolvedModel)
	require.Equal(t, "pass", round.Verdict)
	require.Len(t, prompts, 3)
	require.Len(t, round.Questions, 3)
	for i, q := range round.Questions {
		require.Equal(t, prompts[i], q.Prompt)
		require.Equal(t, "pass", q.Verdict)
		require.Equal(t, 200, q.HTTPStatus)
	}
	require.Equal(t, "42", round.Questions[0].Parsed)
}

func TestAccountQualityProbeClassification(t *testing.T) {
	for _, tc := range []struct {
		name, mime, body, verdict string
		status                    int
		truncated                 bool
	}{
		{"wrong", "application/json", qualityCompleted("43"), "fail", 200, false},
		{"http429", "text/html", "secret-token", "rate_limited", 429, false},
		{"auth", "application/json", "secret-key", "auth_error", 403, false},
		{"body429", "application/json", qualityCompleted("upstream error 429 secret-key"), "unknown", 200, false},
		{"error", "application/json", `{"error":{"message":"secret-key"}}`, "unknown", 200, false},
		{"partial", "application/json", strings.Replace(qualityCompleted("42"), `"status":"completed"`, `"status":"incomplete"`, 1), "unknown", 200, false},
		{"fake_terminal", "text/event-stream", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"42\"}\n\ndata: [DONE]\n\n", "unknown", 200, false},
		{"oversized_answer", "application/json", qualityCompleted(strings.Repeat("1", 2048)), "unknown", 200, true},
		{"oversized_body", "application/json", strings.Repeat(" ", 1<<20), "unknown", 200, true},
		{"server_error", "text/plain", "429 secret-token", "unknown", 503, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			s, _ := qualityProbeFixture(PlatformOpenAI, AccountTypeAPIKey, func(*http.Request, string, int64, int) (*http.Response, error) {
				calls++
				if calls == 1 {
					return qualityProbeResponse(tc.status, tc.mime, tc.body), nil
				}
				return qualityProbeResponse(200, "application/json", qualityCompleted([]string{"B", "7"}[calls-2])), nil
			})
			r := s.ProbeAccountQuality(context.Background(), 41, "alias", "quiz-v1")
			require.Equal(t, tc.verdict, r.Verdict)
			require.Len(t, r.Questions, 3)
			require.Equal(t, tc.status, r.Questions[0].HTTPStatus)
			require.Equal(t, tc.truncated, r.Questions[0].Truncated)
			encoded, err := json.Marshal(r)
			require.NoError(t, err)
			require.NotContains(t, string(encoded), "secret-")
		})
	}
}

func TestAccountQualityProbeRejectsLocally(t *testing.T) {
	s, repo := qualityProbeFixture(PlatformOpenAI, AccountTypeAPIKey, func(*http.Request, string, int64, int) (*http.Response, error) {
		t.Fatal("unexpected upstream charge")
		return nil, nil
	})
	ctx := context.Background()
	for _, args := range [][2]string{{"alias", "future"}, {"", "quiz-v1"}, {"outside-allowlist", "quiz-v1"}} {
		require.Equal(t, "unknown", s.ProbeAccountQuality(ctx, 41, args[0], args[1]).Verdict)
	}
	repo.held = true
	r := s.ProbeAccountQuality(ctx, 41, "alias", "quiz-v1")
	require.Equal(t, "unknown", r.Verdict)
	require.Zero(t, r.Questions[0].HTTPStatus)
	repo.held = false
	repo.account.Schedulable = false
	require.Equal(t, "unknown", s.ProbeAccountQuality(ctx, 41, "alias", "quiz-v1").Verdict)
}

func TestProbeOAuth429NativePinsCompactAndQuotaReset(t *testing.T) {
	now := time.Now()
	s, repo := qualityProbeFixture(PlatformOpenAI, AccountTypeOAuth, func(req *http.Request, _ string, id int64, _ int) (*http.Response, error) {
		require.Equal(t, int64(41), id)
		require.Equal(t, chatgptCodexAPIURL+"/compact", req.URL.String())
		b, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		require.Equal(t, "gpt-6-sol", gjson.GetBytes(b, "model").String())
		require.False(t, gjson.GetBytes(b, "stream").Exists())
		r := qualityProbeResponse(429, "application/json", `{"error":{"type":"usage_limit_reached","resets_in_seconds":10}}`)
		r.Header.Set("Retry-After", "60")
		return r, nil
	})
	status, retry, verdict := s.ProbeOAuth429Native(context.Background(), repo.account, "gpt-6-sol", "/backend-api/codex/responses/compact")
	require.Equal(t, 429, status)
	require.Equal(t, "quota", verdict)
	require.WithinDuration(t, now.Add(time.Minute), retry, time.Second)
}

func TestAccountQualityProbeNativeTextProtocols(t *testing.T) {
	for _, tc := range []struct{ platform, kind, path, model, urlPath, promptPath string }{
		{PlatformAnthropic, AccountTypeAPIKey, "anthropic_messages", "claude-sonnet-4-6", "/v1/messages", "messages.0.content.0.text"},
		{PlatformAnthropic, AccountTypeOAuth, "anthropic_messages", "claude-sonnet-4-6", "/v1/messages", "messages.0.content.0.text"},
		{PlatformOpenAI, AccountTypeAPIKey, "chat_completions", "mini-text", "/v1/chat/completions", "messages.0.content"},
		{PlatformGemini, AccountTypeAPIKey, "gemini_generate_content", "gemini-2.5-flash", "/v1beta/models/gemini-2.5-flash:streamGenerateContent", "contents.0.parts.0.text"},
	} {
		t.Run(tc.platform+"_"+tc.kind, func(t *testing.T) {
			var prompts []string
			s, repo := qualityProbeFixture(tc.platform, tc.kind, func(req *http.Request, _ string, id int64, _ int) (*http.Response, error) {
				require.Equal(t, int64(41), id)
				require.Equal(t, tc.urlPath, req.URL.Path)
				b, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				prompt := gjson.GetBytes(b, tc.promptPath).Str
				require.NotEmpty(t, prompt)
				require.NotContains(t, prompts, prompt)
				answer := []string{"42", "B", "7"}[len(prompts)]
				prompts = append(prompts, prompt)
				if tc.platform != PlatformGemini {
					require.Equal(t, tc.model, gjson.GetBytes(b, "model").Str)
				}
				switch tc.platform {
				case PlatformAnthropic:
					if tc.kind == AccountTypeAPIKey {
						require.Equal(t, "secret-key", req.Header.Get("x-api-key"))
					} else {
						require.Equal(t, "Bearer secret-token", req.Header.Get("Authorization"))
					}
					return qualityProbeResponse(200, "application/json", fmt.Sprintf(`{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":%q}]}`, answer)), nil
				case PlatformGemini:
					require.Equal(t, "secret-key", req.Header.Get("x-goog-api-key"))
					return qualityProbeResponse(200, "text/event-stream", fmt.Sprintf("data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":%q}]},\"finishReason\":\"STOP\"}]}\n\n", answer)), nil
				default:
					return qualityProbeResponse(200, "application/json", fmt.Sprintf(`{"choices":[{"message":{"role":"assistant","content":%q},"finish_reason":"stop"}]}`, answer)), nil
				}
			})
			repo.account.Credentials["model_mapping"] = map[string]any{"alias": tc.model}
			repo.account.Extra = map[string]any{"openai_responses_supported": false}
			repo.held, repo.owner = true, 70
			run := &AccountQualityRun{ID: 1, PlanID: 70, AccountID: 41, RequestedModel: "alias", QuizVersion: "quiz-v1"}
			r := s.ProbeAccountQuality(withAccountQualityProbeRun(context.Background(), run), 41, "alias", "quiz-v1")
			require.Equal(t, "pass", r.Verdict)
			require.Equal(t, tc.path, r.Path)
			require.Len(t, prompts, 3)
			run.PlanID = 71
			r = s.ProbeAccountQuality(withAccountQualityProbeRun(context.Background(), run), 41, "alias", "quiz-v1")
			require.Equal(t, "unknown", r.Verdict)
			require.Zero(t, r.Questions[0].HTTPStatus)
			require.Len(t, prompts, 3)
		})
	}
}

func TestAccountQualityProbeMixedRoundCannotFail(t *testing.T) {
	i := 0
	s, _ := qualityProbeFixture(PlatformOpenAI, AccountTypeAPIKey, func(*http.Request, string, int64, int) (*http.Response, error) {
		i++
		if i == 2 {
			return nil, errors.New("local 429 with secret-key")
		}
		return qualityProbeResponse(200, "application/json", qualityCompleted("19")), nil
	})
	r := s.ProbeAccountQuality(context.Background(), 41, "alias", "quiz-v1")
	require.Equal(t, "unknown", r.Verdict)
	require.Equal(t, "fail", r.Questions[0].Verdict)
	require.Equal(t, "unknown", r.Questions[1].Verdict)
	require.Zero(t, r.Questions[1].HTTPStatus)
	require.Equal(t, "fail", r.Questions[2].Verdict)
}

func TestProbeOAuth429NativeEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, body, mime, want string
		status                 int
	}{
		{"text_429", `data: {"type":"response.completed","response":` + qualityCompleted("Status 429") + "}\n\n", "text/event-stream", "success", 200},
		{"empty_200", "", "text/event-stream", "unknown", 200},
		{"missing_terminal", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"429\"}\n\n", "text/event-stream", "unknown", 200},
		{"transient", `{"error":{"type":"rate_limit_error"}}`, "application/json", "rate_limited", 429},
		{"permanent", `{"error":{"code":"insufficient_quota"}}`, "application/json", "unknown", 429},
		{"partial_error", `{"error":{"type":"usage_limit_`, "application/json", "unknown", 429},
		{"auth", `{"error":"secret"}`, "application/json", "auth_error", 401},
		{"redirect", "", "text/html", "unknown", 307},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			s, repo := qualityProbeFixture(PlatformOpenAI, AccountTypeOAuth, func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
				calls++
				require.Nil(t, req.GetBody)
				require.True(t, HTTPUpstreamRedirectsDisabled(req.Context()))
				require.Equal(t, chatgptCodexAPIURL, req.URL.String())
				return qualityProbeResponse(tc.status, tc.mime, tc.body), nil
			})
			status, _, verdict := s.ProbeOAuth429Native(context.Background(), repo.account, "gpt-6-sol", "/backend-api/codex/responses")
			require.Equal(t, tc.status, status)
			require.Equal(t, tc.want, verdict)
			require.Equal(t, 1, calls)
		})
	}
}
