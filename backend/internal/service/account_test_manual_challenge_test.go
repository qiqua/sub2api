//go:build unit

package service

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func manualChallengeResponse(t *testing.T, protocol, answer string) *http.Response {
	t.Helper()
	if protocol == APIProtocolAnthropic {
		return pelicanClaudeSSEResponse(t, answer)
	}
	quoted, err := json.Marshal(answer)
	require.NoError(t, err)
	var frame string
	switch protocol {
	case APIProtocolChatCompletions:
		frame = fmt.Sprintf(`{"choices":[{"index":0,"delta":{"content":%s},"finish_reason":"stop"}]}`, quoted)
	case APIProtocolResponses:
		frame = fmt.Sprintf(`{"type":"response.completed","response":{"status":"completed","error":null,"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":%s}]}]}}`, quoted)
	case PlatformGemini:
		frame = fmt.Sprintf(`{"candidates":[{"content":{"parts":[{"text":%s}]},"finishReason":"STOP"}]}`, quoted)
	default:
		t.Fatalf("unexpected protocol %q", protocol)
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader("data: " + frame + "\n\n"))}
}

func TestManualChallengeNativeAccounts(t *testing.T) {
	for _, tc := range []struct{ platform, model, protocol, mode, path, promptPath string }{
		{PlatformAnthropic, "claude-sonnet-4-6", APIProtocolAnthropic, "", "/messages", "messages.0.content.0.text"},
		{PlatformOpenAI, "gpt-5.4", APIProtocolResponses, "", "/responses", "input.0.content.0.text"},
		{PlatformOpenAI, "gpt-5.4", APIProtocolChatCompletions, APIProtocolChatCompletions, "/chat/completions", "messages.0.content"},
		{PlatformGemini, "gemini-2.5-flash", PlatformGemini, "", ":streamGenerateContent", "contents.0.parts.0.text"},
		{PlatformAntigravity, "gemini-2.5-flash", PlatformGemini, "", ":streamGenerateContent", "contents.0.parts.0.text"},
		{PlatformGrok, "grok-4.3", APIProtocolResponses, "", "/responses", "input"},
		{PlatformKimi, "kimi-for-coding", APIProtocolChatCompletions, APIProtocolAdaptive, "/chat/completions", "messages.0.content"},
		{PlatformDeepseek, "deepseek-flash", APIProtocolResponses, APIProtocolResponses, "/responses", "input.0.content.0.text"},
		{PlatformZhipu, "glm-5.3", APIProtocolAnthropic, APIProtocolAnthropic, "/messages", "messages.0.content.0.text"},
		{PlatformMiniMax, "MiniMax-M3", APIProtocolChatCompletions, APIProtocolAdaptive, "/chat/completions", "messages.0.content"},
		{PlatformOpenCodeGo, "minimax-m3", APIProtocolAnthropic, APIProtocolAnthropic, "/messages", "messages.0.content.0.text"},
		{PlatformCommandCode, "deepseek/deepseek-v4-flash", APIProtocolChatCompletions, APIProtocolChatCompletions, "/chat/completions", "messages.0.content"},
		{PlatformCline, "deepseek/deepseek-v4-flash", APIProtocolChatCompletions, APIProtocolChatCompletions, "/chat/completions", "messages.0.content"},
	} {
		for _, mode := range []string{AccountTestModePelican, AccountTestModeTihu} {
			t.Run(tc.platform+"/"+tc.protocol+"/"+mode, func(t *testing.T) {
				account := adaptiveCNAccountTestAccount(71, tc.platform)
				const alias = "test-alias"
				account.Credentials["model_mapping"] = map[string]any{alias: tc.model}
				account.Credentials["api_protocol"] = tc.mode
				account.Credentials["base_url"] = "https://provider.example"
				if tc.platform == PlatformOpenAI && tc.protocol == APIProtocolChatCompletions {
					account.Extra = map[string]any{"openai_responses_mode": "force_chat_completions"}
				}
				prompt, answer := "Draw a small bird in SVG.", "<svg></svg>"
				var opts AccountTestOptions
				if mode == AccountTestModeTihu {
					prompt, answer = "What is eight times seven?", "56"
					opts.ExpectedAnswer = answer
				}
				svc, upstream := adaptiveCNAccountTestService(account, manualChallengeResponse(t, tc.protocol, answer))
				c, rec := newTestContext()
				err := svc.TestAccountConnection(c, account.ID, alias, prompt, mode, opts)
				require.NoError(t, err, "%s", rec.Body.String())
				require.Len(t, upstream.requests, 1, "one submitted question should issue one inference")
				require.True(t, strings.HasSuffix(upstream.lastReq.URL.Path, tc.path), "%s", upstream.lastReq.URL.String())
				require.Equal(t, prompt, gjson.GetBytes(upstream.lastBody, tc.promptPath).String())
				if tc.protocol == PlatformGemini {
					require.Contains(t, upstream.lastReq.URL.Path, tc.model)
				} else {
					require.Equal(t, tc.model, gjson.GetBytes(upstream.lastBody, "model").String())
				}
				require.NotContains(t, string(upstream.lastBody), `"expected_answer"`)
				if mode == AccountTestModeTihu {
					require.NotContains(t, string(upstream.lastBody), `"56"`)
				}
				require.Equal(t, 1, strings.Count(rec.Body.String(), `"type":"test_complete"`))
				require.NotContains(t, rec.Body.String(), `"type":"error"`)
			})
		}
	}
}

func TestTihuOAuthWithCustomAnswer(t *testing.T) {
	for _, test := range []struct{ name, reply string }{{"match", " 103\n"}, {"mismatch", "104"}} {
		t.Run(test.name, func(t *testing.T) {
			a := &Account{ID: 85, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"access_token": "fixture"}}
			svc, upstream := adaptiveCNAccountTestService(a, manualChallengeResponse(t, APIProtocolResponses, test.reply))
			c, rec := newTestContext()
			err := svc.TestAccountConnection(c, a.ID, "gpt-5.6-sol", "What is 100 plus 3?", AccountTestModeTihu, AccountTestOptions{ExpectedAnswer: "103"})
			require.Len(t, upstream.requests, 1)
			require.Equal(t, "What is 100 plus 3?", gjson.GetBytes(upstream.lastBody, "input.0.content.0.text").String())
			require.Equal(t, "Bearer fixture", upstream.lastReq.Header.Get("Authorization"))
			require.NotContains(t, string(upstream.lastBody), `"103"`)
			if test.name == "match" {
				require.NoError(t, err)
				require.Equal(t, 1, strings.Count(rec.Body.String(), `"type":"test_complete"`))
			} else {
				require.ErrorContains(t, err, "reference answer")
				require.NotContains(t, rec.Body.String(), `"type":"test_complete"`)
				require.Equal(t, 1, strings.Count(rec.Body.String(), `"type":"error"`))
			}
		})
	}
}

func TestManualChallengeRejectsInvalidRequestBeforeForward(t *testing.T) {
	for _, tc := range []struct{ name, model, target, prompt, expected string }{
		{"missing reference", "alias", "gpt-5.6-sol", "Custom question", ""},
		{"missing question", "alias", "gpt-5.6-sol", "", "103"},
		{"overlong question", "alias", "gpt-5.6-sol", strings.Repeat("a", 16385), "103"},
		{"overlong answer", "alias", "gpt-5.6-sol", "question", strings.Repeat("a", 1025)},
		{"mapped media", "alias", "gpt-image-2", "", ""},
		{"unmapped", "other", "gpt-5.6-sol", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &Account{ID: 85, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"model_mapping": map[string]any{"alias": tc.target}}}
			svc, upstream := adaptiveCNAccountTestService(a)
			c, rec := newTestContext()
			err := svc.TestAccountConnection(c, a.ID, tc.model, tc.prompt, AccountTestModeTihu, AccountTestOptions{ExpectedAnswer: tc.expected})
			require.Error(t, err)
			require.Empty(t, upstream.requests)
			require.NotContains(t, rec.Body.String(), `"type":"test_complete"`)
		})
	}
}
