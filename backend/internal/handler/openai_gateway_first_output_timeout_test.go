package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestOpenAIForwardMayFailoverOnlyAfterNonSemanticWrite(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	before := service.OpenAICompactKeepaliveAdjustedWrittenSize(c)

	_, err := fmt.Fprint(c.Writer, ":\n\n")
	require.NoError(t, err)
	c.Writer.Flush()

	require.True(t, openAIForwardMayFailover(c, before, &service.UpstreamFailoverError{
		SafeToFailoverAfterWrite: true,
	}))
	require.False(t, openAIForwardMayFailover(c, before, &service.UpstreamFailoverError{}))
}

func TestOpenAIFirstOutputFailoverStopsAfterOneAccountSwitch(t *testing.T) {
	failoverErr := &service.UpstreamFailoverError{
		StatusCode:               http.StatusGatewayTimeout,
		ResponseBody:             []byte(`{"error":{"type":"first_output_timeout"}}`),
		SafeToFailoverAfterWrite: true,
	}
	count := 0

	require.False(t, openAIFirstOutputFailoverExhausted(failoverErr, &count, 1))
	require.Equal(t, 1, count)
	require.True(t, openAIFirstOutputFailoverExhausted(failoverErr, &count, 1))
	require.Equal(t, 1, count)
}

func TestOpenAIFirstOutputFailoverDisabledByMaxSwitches(t *testing.T) {
	failoverErr := &service.UpstreamFailoverError{
		StatusCode:               http.StatusGatewayTimeout,
		ResponseBody:             []byte(`{"error":{"type":"first_output_timeout"}}`),
		SafeToFailoverAfterWrite: true,
	}
	count := 0

	require.True(t, openAIFirstOutputFailoverExhausted(failoverErr, &count, 0))
	require.Zero(t, count)
}

func TestOpenAIPreOutputTimeoutsShareSwitchLimit(t *testing.T) {
	count := 0
	idle := &service.UpstreamFailoverError{SafeToFailoverAfterWrite: true, PreOutputIdleTimeout: true}
	first := &service.UpstreamFailoverError{
		StatusCode:               http.StatusGatewayTimeout,
		ResponseBody:             []byte(`{"error":{"type":"first_output_timeout"}}`),
		SafeToFailoverAfterWrite: true,
	}
	require.False(t, openAIFirstOutputFailoverExhausted(idle, &count, 1))
	require.True(t, openAIFirstOutputFailoverExhausted(first, &count, 1))
	require.Equal(t, 1, count)
}

func TestOpenAIFirstOutputFailoverLimitIgnoresOtherSafeErrors(t *testing.T) {
	failoverErr := &service.UpstreamFailoverError{SafeToFailoverAfterWrite: true}
	count := 0

	require.False(t, openAIFirstOutputFailoverExhausted(failoverErr, &count, 0))
	require.Zero(t, count)
}

func TestOpenAIRequestAllowsFailoverReplayStopsCanceledClient(t *testing.T) {
	require.False(t, openAIRequestAllowsFailoverReplay(nil))

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	requestCtx, cancel := context.WithCancel(context.Background())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil).WithContext(requestCtx)

	require.True(t, openAIRequestAllowsFailoverReplay(c))
	cancel()
	require.False(t, openAIRequestAllowsFailoverReplay(c))
}
