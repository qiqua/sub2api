//go:build unit

package service

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func pelicanClaudeSSEResponse(t *testing.T, output string) *http.Response {
	t.Helper()
	contentEvent, err := json.Marshal(map[string]any{
		"type": "content_block_delta",
		"delta": map[string]any{
			"type": "text_delta",
			"text": output,
		},
	})
	require.NoError(t, err)
	stopEvent, err := json.Marshal(map[string]any{"type": "message_stop"})
	require.NoError(t, err)

	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body: io.NopCloser(strings.NewReader(
			"data: " + string(contentEvent) + "\n\n" +
				"data: " + string(stopEvent) + "\n\n",
		)),
	}
}

func TestTestPelicanAccountConnection_ClaudeValidatesHTMLOutput(t *testing.T) {
	prompt := "draw this custom pelican animation"
	account := &Account{
		ID:          991,
		Platform:    PlatformAnthropic,
		Type:        AccountTypeOAuth,
		Concurrency: 1,
		Credentials: map[string]any{"access_token": "test-token"},
	}

	for _, tc := range []struct {
		name       string
		output     string
		wantErr    string
		wantPassed bool
	}{
		{
			name:       "valid html",
			output:     "<!doctype html><html><body><svg></svg></body></html>",
			wantPassed: true,
		},
		{
			name:    "empty output",
			output:  "",
			wantErr: "pelican output is empty",
		},
		{
			name:    "plain text",
			output:  "I can describe the animation, but I cannot draw it.",
			wantErr: "pelican output is not HTML or SVG",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &mockAccountRepoForGemini{accountsByID: map[int64]*Account{account.ID: account}}
			upstream := &queuedHTTPUpstream{responses: []*http.Response{pelicanClaudeSSEResponse(t, tc.output)}}
			svc := &AccountTestService{accountRepo: repo, httpUpstream: upstream, tlsFPProfileService: &TLSFingerprintProfileService{}}
			c, recorder := newTestContext()

			err := svc.TestAccountConnection(c, account.ID, "claude-sonnet-4-6", prompt, AccountTestModePelican)

			if tc.wantPassed {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.wantErr)
			}
			require.Len(t, upstream.requests, 1)
			body, readErr := io.ReadAll(upstream.requests[0].Body)
			require.NoError(t, readErr)
			require.Equal(t, prompt, gjson.GetBytes(body, "messages.0.content.0.text").String())
			if tc.wantPassed {
				require.Contains(t, recorder.Body.String(), `"type":"test_complete","success":true`)
			} else {
				require.Contains(t, recorder.Body.String(), tc.wantErr)
				require.NotContains(t, recorder.Body.String(), `"type":"test_complete","success":true`)
			}
		})
	}
}

func TestPelicanUsesVertexTransportForServiceAccount(t *testing.T) {
	account := &Account{
		ID:          992,
		Platform:    PlatformAnthropic,
		Type:        AccountTypeServiceAccount,
		Concurrency: 1,
	}
	repo := &mockAccountRepoForGemini{accountsByID: map[int64]*Account{account.ID: account}}
	svc := &AccountTestService{accountRepo: repo}
	c, recorder := newTestContext()

	err := svc.TestAccountConnection(c, account.ID, "claude-sonnet-4-6", "draw a pelican", AccountTestModePelican)

	require.ErrorContains(t, err, "Claude token provider not configured")
	require.NotContains(t, recorder.Body.String(), `"type":"test_complete"`)
}
