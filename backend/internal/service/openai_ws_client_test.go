package service

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCoderOpenAIWSClientDialer_ProxyHTTPClientReuse(t *testing.T) {
	dialer := newDefaultOpenAIWSClientDialer()
	impl, ok := dialer.(*coderOpenAIWSClientDialer)
	require.True(t, ok)

	c1, err := impl.proxyHTTPClient("http://127.0.0.1:8080")
	require.NoError(t, err)
	c2, err := impl.proxyHTTPClient("http://127.0.0.1:8080")
	require.NoError(t, err)
	require.Same(t, c1, c2, "同一代理地址应复用同一个 HTTP 客户端")

	c3, err := impl.proxyHTTPClient("http://127.0.0.1:8081")
	require.NoError(t, err)
	require.NotSame(t, c1, c3, "不同代理地址应分离客户端")
}

func TestCoderOpenAIWSClientDialer_ProxyHTTPClientInvalidURL(t *testing.T) {
	dialer := newDefaultOpenAIWSClientDialer()
	impl, ok := dialer.(*coderOpenAIWSClientDialer)
	require.True(t, ok)

	_, err := impl.proxyHTTPClient("://bad")
	require.Error(t, err)
}

func TestCoderOpenAIWSClientDialer_TransportMetricsSnapshot(t *testing.T) {
	dialer := newDefaultOpenAIWSClientDialer()
	impl, ok := dialer.(*coderOpenAIWSClientDialer)
	require.True(t, ok)

	_, err := impl.proxyHTTPClient("http://127.0.0.1:18080")
	require.NoError(t, err)
	_, err = impl.proxyHTTPClient("http://127.0.0.1:18080")
	require.NoError(t, err)
	_, err = impl.proxyHTTPClient("http://127.0.0.1:18081")
	require.NoError(t, err)

	snapshot := impl.SnapshotTransportMetrics()
	require.Equal(t, int64(1), snapshot.ProxyClientCacheHits)
	require.Equal(t, int64(2), snapshot.ProxyClientCacheMisses)
	require.InDelta(t, 1.0/3.0, snapshot.TransportReuseRatio, 0.0001)
}

func TestCoderOpenAIWSClientDialer_ProxyClientCacheCapacity(t *testing.T) {
	dialer := newDefaultOpenAIWSClientDialer()
	impl, ok := dialer.(*coderOpenAIWSClientDialer)
	require.True(t, ok)

	total := openAIWSProxyClientCacheMaxEntries + 32
	for i := 0; i < total; i++ {
		_, err := impl.proxyHTTPClient(fmt.Sprintf("http://127.0.0.1:%d", 20000+i))
		require.NoError(t, err)
	}

	impl.proxyMu.Lock()
	cacheSize := len(impl.proxyClients)
	impl.proxyMu.Unlock()

	require.LessOrEqual(t, cacheSize, openAIWSProxyClientCacheMaxEntries, "代理客户端缓存应受容量上限约束")
}

func TestCoderOpenAIWSClientDialer_ProxyClientCacheIdleTTL(t *testing.T) {
	dialer := newDefaultOpenAIWSClientDialer()
	impl, ok := dialer.(*coderOpenAIWSClientDialer)
	require.True(t, ok)

	oldProxy := "http://127.0.0.1:28080"
	_, err := impl.proxyHTTPClient(oldProxy)
	require.NoError(t, err)

	impl.proxyMu.Lock()
	oldEntry := impl.proxyClients[oldProxy]
	require.NotNil(t, oldEntry)
	oldEntry.lastUsedUnixNano = time.Now().Add(-openAIWSProxyClientCacheIdleTTL - time.Minute).UnixNano()
	impl.proxyMu.Unlock()

	// 触发一次新的代理获取，驱动 TTL 清理。
	_, err = impl.proxyHTTPClient("http://127.0.0.1:28081")
	require.NoError(t, err)

	impl.proxyMu.Lock()
	_, exists := impl.proxyClients[oldProxy]
	impl.proxyMu.Unlock()

	require.False(t, exists, "超过空闲 TTL 的代理客户端应被回收")
}

func TestCoderOpenAIWSClientDialer_ProxyTransportTLSHandshakeTimeout(t *testing.T) {
	dialer := newDefaultOpenAIWSClientDialer()
	impl, ok := dialer.(*coderOpenAIWSClientDialer)
	require.True(t, ok)

	client, err := impl.proxyHTTPClient("http://127.0.0.1:38080")
	require.NoError(t, err)
	require.NotNil(t, client)

	transport, ok := client.Transport.(*http.Transport)
	require.True(t, ok)
	require.NotNil(t, transport)
	require.Equal(t, 10*time.Second, transport.TLSHandshakeTimeout)
}

func TestCoderOpenAIWSClientConn_DoesNotSupportIdlePingWithoutReader(t *testing.T) {
	require.False(t, (&coderOpenAIWSClientConn{}).SupportsIdlePingWithoutReader())
}

type wsHandshakeRoundTripper func(*http.Request) (*http.Response, error)

func (f wsHandshakeRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type wsHandshakePartialReader struct {
	body []byte
	err  error
}

func (r *wsHandshakePartialReader) Read(p []byte) (int, error) {
	if len(r.body) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.body)
	r.body = r.body[n:]
	return n, r.err
}

func (r *wsHandshakePartialReader) Close() error { return nil }

func TestOpenAIWSHandshakeTransportRetainsBoundedErrorPrefix(t *testing.T) {
	prefix := `{"error":{"code":"context_length_exceeded"}}`
	oversized := prefix + strings.Repeat("x", upstreamContextEvidenceLimit)
	readErr := errors.New("body interrupted")

	for _, tc := range []struct {
		name string
		body io.ReadCloser
	}{
		{name: "oversized", body: io.NopCloser(strings.NewReader(oversized))},
		{name: "partial read", body: &wsHandshakePartialReader{body: []byte(prefix), err: readErr}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := &openAIWSHandshakeTransport{
				base: wsHandshakeRoundTripper(func(*http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode:    http.StatusBadGateway,
						ContentLength: int64(len(oversized)),
						Body:          tc.body,
					}, nil
				}),
			}

			resp, err := transport.RoundTrip(&http.Request{})
			require.NoError(t, err)
			require.NotNil(t, resp)
			require.NotEmpty(t, transport.body)
			require.LessOrEqual(t, len(transport.body), upstreamContextEvidenceLimit)
			require.True(t, strings.HasPrefix(string(transport.body), prefix))
			if tc.name == "partial read" {
				require.Equal(t, prefix, string(transport.body))
			}
		})
	}
}

func TestOpenAIWSHandshakeTransportLeavesSuccessfulUpgradeUntouched(t *testing.T) {
	body := io.NopCloser(strings.NewReader("upgrade body"))
	resp := &http.Response{StatusCode: http.StatusSwitchingProtocols, Body: body}
	transport := &openAIWSHandshakeTransport{
		base: wsHandshakeRoundTripper(func(*http.Request) (*http.Response, error) {
			return resp, nil
		}),
	}

	got, err := transport.RoundTrip(&http.Request{})
	require.NoError(t, err)
	require.Same(t, resp, got)
	require.Nil(t, transport.body)
	gotBody, err := io.ReadAll(got.Body)
	require.NoError(t, err)
	require.Equal(t, "upgrade body", string(gotBody))
}
