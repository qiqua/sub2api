package service

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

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
