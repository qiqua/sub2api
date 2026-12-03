package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestChannelMonitorV3GatewaySendsChallengeToSelectedModel(t *testing.T) {
	account := structuredInputRetryTestAccount()
	account.Extra[openai_compat.ExtraKeyResponsesSupported] = false
	transport := &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(`{"id":"probe","object":"chat.completion","model":"gpt-5.4","choices":[{"index":0,"message":{"role":"assistant","content":"19"},"finish_reason":"stop"}]}`)),
	}}
	runner := channelMonitorV3Gateway{openai: &OpenAIGatewayService{cfg: structuredInputRetryTestConfig(), httpUpstream: transport}}
	answer, id, cost, err := runner.complete(context.Background(), account, "gpt-5.4", "What is 8 + 11?", "low")
	require.NoError(t, err)
	require.Equal(t, "19", answer)
	require.Equal(t, account.ID, id)
	require.Nil(t, cost, "missing usage must not invent a cost")
	require.Len(t, transport.requests, 1)
	require.Equal(t, "gpt-5.4", gjson.GetBytes(transport.lastBody, "model").String())
	require.Equal(t, "What is 8 + 11?", gjson.GetBytes(transport.lastBody, "messages.0.content").String())
	require.Equal(t, "low", gjson.GetBytes(transport.lastBody, "reasoning_effort").String())
}
