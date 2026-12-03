package service

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type wsQualityConsumerRepo struct {
	AccountRepository
	held func(account, group int64, model string) bool
}

func (r wsQualityConsumerRepo) AccountQualityHeld(_ context.Context, account, group int64, model string) (bool, error) {
	return r.held(account, group, model), nil
}

func newWSQualityConsumerService(repo wsQualityConsumerRepo, upstream *stagedPassthroughConn) *OpenAIGatewayService {
	svc := NewOpenAIGatewayService(repo, nil, nil, nil, nil, nil, nil, passthroughLifecycleConfig(), nil, nil, nil, nil, nil, &httpUpstreamRecorder{}, nil, nil, nil, nil, nil, nil, nil, nil)
	svc.openaiWSPassthroughDialer = &stagedPassthroughDialer{conn: upstream}
	return svc
}

func TestWSQualityConsumerMappedContinuation(t *testing.T) {
	for _, tc := range []struct {
		name, frame           string
		continuation, unknown bool
	}{
		{name: "omitted_model_remapped", frame: `{"type":"response.create"}`, continuation: true},
		{name: "explicit_alias_remapped", frame: `{"type":"response.create","model":"public"}`, continuation: true},
		{name: "session_model_overrides_unrelated_top_level", frame: `{"type":"session.update","model":"healthy","session":{"model":"held"}}`},
		{name: "unknown_session_model", frame: `{"type":"session.update","session":{"model":42}}`, unknown: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := passthroughLifecycleAccount()
			upstream := newStagedPassthroughConn()
			var observed atomic.Bool
			const group int64 = 782
			repo := wsQualityConsumerRepo{held: func(id, gid int64, model string) bool {
				if id == account.ID && gid == group && model == "held" {
					observed.Store(true)
					return true
				}
				return false
			}}
			svc := newWSQualityConsumerService(repo, upstream)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			gid := group
			ctx = withQualityRouteGroup(ctx, &gid)
			var held, released atomic.Int32
			hooks := &OpenAIWSIngressHooks{
				MapRequestModel: func(turn int, _ string) (string, error) {
					if turn == 1 {
						return "healthy", nil
					}
					return "held", nil
				},
				BeforeTurn: func(int) error { held.Add(1); return nil },
				AfterTurn: func(turn int, _ *OpenAIForwardResult, err error) {
					if turn == 2 && err != nil {
						released.Add(1)
					}
				},
			}
			server, done := startPassthroughHookRecordingServer(t, ctx, svc, account, hooks)
			defer server.Close()
			client := dialPassthroughLifecycleClient(t, server)
			defer func() { _ = client.CloseNow() }()
			require.Equal(t, "healthy", gjson.GetBytes(requirePassthroughUpstreamWrite(t, upstream, time.Second), "model").String())
			upstream.Send(`{"type":"response.completed","response":{"id":"resp_one","model":"healthy"}}`)
			_, err := readPassthroughLifecycleFrame(t, client, time.Second)
			require.NoError(t, err)
			require.NoError(t, client.Write(ctx, coderws.MessageBinary, []byte(tc.frame)))
			// Reading the close frame completes the peer's close handshake.
			_, err = readPassthroughLifecycleFrame(t, client, time.Second)
			require.Equal(t, coderws.StatusPolicyViolation, coderws.CloseStatus(err))
			select {
			case frame := <-upstream.writes:
				t.Fatalf("denied frame reached upstream: %s", frame)
			case err := <-done:
				require.ErrorIs(t, err, errAccountQualityHeld)
			case <-ctx.Done():
				t.Fatal("session did not reject held route")
			}
			require.Empty(t, upstream.writes)
			require.Equal(t, !tc.unknown, observed.Load())
			if tc.continuation {
				require.EqualValues(t, 1, held.Load())
				require.EqualValues(t, 1, released.Load())
			}
		})
	}
}

func TestWSQualityConsumerRejectsUnknownGroup(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	upstream := newStagedPassthroughConn()
	repo := wsQualityConsumerRepo{held: func(int64, int64, string) bool { return false }}
	var released atomic.Int32
	hooks := &OpenAIWSIngressHooks{AfterTurn: func(turn int, _ *OpenAIForwardResult, err error) {
		if turn == 1 && err != nil {
			released.Add(1)
		}
	}}
	server, done := startPassthroughHookRecordingServer(t, ctx, newWSQualityConsumerService(repo, upstream), passthroughLifecycleAccount(), hooks)
	defer server.Close()
	client := dialPassthroughLifecycleClientWithPayload(t, server, `{"type":"response.create","model":"healthy","group_id":782}`)
	defer func() { _ = client.CloseNow() }()
	select {
	case err := <-done:
		require.ErrorIs(t, err, errAccountQualityHeld)
	case frame := <-upstream.writes:
		t.Fatalf("frame without trusted group reached upstream: %s", frame)
	case <-ctx.Done():
		t.Fatal("session did not reject unknown group")
	}
	require.EqualValues(t, 1, released.Load())
	require.Empty(t, upstream.writes)
}

type wsQualityPooledConn struct{ *stagedPassthroughConn }

func (c wsQualityPooledConn) WriteJSON(ctx context.Context, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return c.WriteFrame(ctx, coderws.MessageText, body)
}

func TestWSQualityConsumerPooledContinuation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	group := int64(53)
	ctx = withQualityRouteGroup(ctx, &group)
	account := passthroughLifecycleAccount()
	account.Extra["openai_apikey_responses_websockets_v2_mode"] = OpenAIWSIngressModeCtxPool
	account.Credentials["model_mapping"] = map[string]any{"channel-first": "wire-first", "channel-next": "wire-held"}
	upstream := newStagedPassthroughConn()
	repo := wsQualityConsumerRepo{held: func(id, gid int64, model string) bool {
		return id == account.ID && gid == group && model == "wire-held"
	}}
	svc := newWSQualityConsumerService(repo, nil)
	svc.getOpenAIWSConnPool().setClientDialerForTest(&stagedPassthroughDialer{conn: wsQualityPooledConn{upstream}})
	defer svc.getOpenAIWSConnPool().Close()
	var acquisitions, releases atomic.Int32
	hooks := &OpenAIWSIngressHooks{
		MapRequestModel: func(turn int, _ string) (string, error) {
			if turn == 1 {
				return "channel-first", nil
			}
			return "channel-next", nil
		},
		BeforeTurn: func(turn int) error {
			if turn == 2 {
				acquisitions.Add(1)
			}
			return nil
		},
		AfterTurn: func(turn int, _ *OpenAIForwardResult, err error) {
			if turn == 2 && err != nil {
				releases.Add(1)
			}
		},
	}
	server, done := startPassthroughHookRecordingServer(t, ctx, svc, account, hooks)
	defer server.Close()
	client := dialPassthroughLifecycleClient(t, server)
	defer func() { _ = client.CloseNow() }()
	require.Equal(t, "wire-first", gjson.GetBytes(requirePassthroughUpstreamWrite(t, upstream, time.Second), "model").String())
	upstream.Send(`{"type":"response.completed","response":{"id":"resp_first","model":"wire-first"}}`)
	event, err := readPassthroughLifecycleFrame(t, client, time.Second)
	require.NoError(t, err)
	require.Equal(t, "response.completed", gjson.GetBytes(event, "type").String())
	require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create","previous_response_id":"resp_first"}`)))
	select {
	case err := <-done:
		require.ErrorIs(t, err, errAccountQualityHeld)
	case <-ctx.Done():
		t.Fatal("pooled continuation did not reject held route")
	}
	require.Empty(t, upstream.writes)
	require.EqualValues(t, 1, acquisitions.Load())
	require.EqualValues(t, 1, releases.Load())
}
