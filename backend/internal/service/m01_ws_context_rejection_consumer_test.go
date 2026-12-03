package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestM01WSContextRejectionConsumer(t *testing.T) {
	const (
		publicMessage = "Input exceeds the model context window. Shorten or compact the conversation and try again."
		failed        = `{"type":"response.failed","response":{"id":"resp_m01","status":"failed","instructions":"private-instructions","output":[{"text":"private-output"}],"error":{"type":"invalid_request_error","code":"context_length_exceeded","message":"private-provider-detail","status_code":400}}}`
		bare          = `{"type":"error","error":{"status":422,"message":"prompt is too long: private-input"}}`
	)
	for _, mode := range []string{OpenAIWSIngressModeCtxPool, OpenAIWSIngressModePassthrough} {
		for _, tc := range []struct {
			name          string
			handshakeBody string
			ordinary502   bool
			frameType     coderws.MessageType
			frame         string
		}{
			// Put the authoritative error past the WebSocket library's diagnostic prefix.
			{name: "handshake_502", handshakeBody: `{"input":"` + strings.Repeat("private-input", 100) + `","error":{"code":"context_length_exceeded","message":"private-provider-detail"}}`},
			{name: "handshake_502_echo_only", handshakeBody: `{"input":"context_length_exceeded","error":{"message":"bad gateway"}}`, ordinary502: true},
			{name: "error_422_then_failed", frameType: coderws.MessageText, frame: bare},
			{name: "failed_400", frameType: coderws.MessageText, frame: failed},
			{name: "binary_failed_400", frameType: coderws.MessageBinary, frame: failed},
		} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				var upgrades, creates atomic.Int32
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					upgrades.Add(1)
					if tc.handshakeBody != "" {
						w.WriteHeader(http.StatusBadGateway)
						_, _ = io.WriteString(w, tc.handshakeBody)
						return
					}
					conn, err := coderws.Accept(w, r, nil)
					if err != nil {
						t.Errorf("upstream upgrade: %v", err)
						return
					}
					defer func() { _ = conn.CloseNow() }()
					ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
					defer cancel()
					for {
						_, msg, err := conn.Read(ctx)
						if err != nil {
							return
						}
						if typ := gjson.GetBytes(msg, "type").Str; typ != "response.create" {
							t.Errorf("upstream received %q", typ)
							return
						}
						creates.Add(1)
						if err := conn.Write(ctx, tc.frameType, []byte(tc.frame)); err != nil {
							return
						}
						if tc.frame == bare {
							// The provider can send both events for one rejected create.
							_ = conn.Write(ctx, coderws.MessageText, []byte(failed))
						}
					}
				}))
				defer upstream.Close()

				cfg := passthroughLifecycleConfig()
				account := passthroughLifecycleAccount()
				account.Extra["openai_apikey_responses_websockets_v2_mode"] = mode
				account.Credentials["base_url"] = upstream.URL
				svc := newPassthroughLifecycleService(cfg, nil)
				svc.openaiWSPassthroughDialer = newDefaultOpenAIWSClientDialer()
				svc.rateLimitService = NewRateLimitService(transientCooldownAccountRepo{}, nil, cfg, nil, nil)
				defer svc.getOpenAIWSConnPool().Close()

				// Two independent rejections reach the ordinary 502 model cooldown threshold.
				for i := int32(1); i <= 2; i++ {
					func() {
						ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
						defer cancel()
						var ops *gin.Context
						server, returned := startPassthroughLifecycleServerWithHooks(t, ctx, svc, account, func(c *gin.Context) *OpenAIWSIngressHooks {
							ops = c
							return nil
						})
						defer server.Close()
						client := dialPassthroughLifecycleClient(t, server)
						defer func() { _ = client.CloseNow() }()
						_, frame, err := client.Read(ctx)
						if tc.ordinary502 {
							require.Error(t, err, "ordinary dial failure must not emit a context rejection frame")
							select {
							case err := <-returned:
								require.Error(t, err)
								require.NotErrorIs(t, err, ErrUpstreamContextRejection)
							case <-ctx.Done():
								t.Fatal("forwarder did not return after ordinary 502")
							}
							require.False(t, ops.GetBool(OpsContextRejectionKey))
							return
						}
						require.NoError(t, err)
						require.NotContains(t, string(frame), "private-")
						require.True(t, gjson.ValidBytes(frame))
						require.Equal(t, "response.failed", gjson.GetBytes(frame, "type").Str)
						require.Equal(t, "failed", gjson.GetBytes(frame, "response.status").Str)
						require.Equal(t, "[]", gjson.GetBytes(frame, "response.output").Raw)
						require.Equal(t, "invalid_request_error", gjson.GetBytes(frame, "response.error.type").Str)
						require.Equal(t, "context_length_exceeded", gjson.GetBytes(frame, "response.error.code").Str)
						require.Equal(t, publicMessage, gjson.GetBytes(frame, "response.error.message").Str)
						_, extra, err := client.Read(ctx)
						require.Errorf(t, err, "unexpected second downstream frame: %s", extra)
						require.NoError(t, ctx.Err(), "forwarder did not finish after the rejection")
						select {
						case err := <-returned:
							require.ErrorIs(t, err, ErrUpstreamContextRejection)
							var failover *UpstreamFailoverError
							require.False(t, errors.As(err, &failover))
						case <-ctx.Done():
							t.Fatal("forwarder did not return")
						}
						visible, ok := GetOpsStreamError(ops)
						require.True(t, ok)
						require.Equal(t, http.StatusBadRequest, visible.IntendedStatus)
						require.True(t, visible.ContextRejection && visible.RequestScoped)
						require.False(t, visible.CountTowardsSLA)
					}()
					require.Equal(t, i, upgrades.Load(), "unexpected upgrade retry")
					if tc.handshakeBody != "" {
						require.Zero(t, creates.Load())
					} else {
						require.Equal(t, i, creates.Load(), "unexpected request replay")
					}
				}
				require.False(t, svc.isOpenAIAccountRuntimeBlocked(account))
				require.Equal(t, tc.ordinary502, svc.isOpenAIAccountModelRuntimeBlocked(account, "gpt-5.1"))
			})
		}
	}
}
