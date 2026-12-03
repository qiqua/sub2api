package service

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUpstreamContextRejectionEvidence(t *testing.T) {
	const canonical = `{"input":"overloaded","error":{"code":"context_length_exceeded"}}`
	const prose = `{"response":{"error":{"message":"Prompt is too long"}}}`
	for _, status := range []int{400, 422, 502} {
		require.True(t, IsUpstreamContextRejection(status, []byte(canonical)))
		require.Equal(t, status != 502, IsUpstreamContextRejection(status, []byte(prose)))
	}
	for _, status := range []int{200, 401, 403, 413, 429, 500, 503, 529} {
		require.False(t, IsUpstreamContextRejection(status, []byte(canonical)))
	}
	for _, body := range []string{
		`{"input":{"code":"context_length_exceeded"},"error":{"message":"relay unavailable"}}`,
		`{"error":{"message":{"input":"context_length_exceeded"}}}`,
		`{"message":"context_length_exceeded"}`, `context_length_exceeded`, canonical[:len(canonical)-1], canonical + "{}",
	} {
		require.False(t, IsUpstreamContextRejection(400, []byte(body)), body)
	}
	atLimit := append([]byte(canonical), bytes.Repeat([]byte(" "), 64*1024-len(canonical))...)
	require.True(t, IsUpstreamContextRejection(502, atLimit))
	require.False(t, IsUpstreamContextRejection(502, append(atLimit, ' ')))
}

type contextRejectionTestBody struct {
	io.Reader
	closed bool
}

func (b *contextRejectionTestBody) Close() error { b.closed = true; return nil }

type contextRejectionTestReadError struct{ err error }

func (r contextRejectionTestReadError) Read([]byte) (int, error) { return 0, r.err }

func TestContextRejectionProbePreservesResponse(t *testing.T) {
	const canonical = `{"error":{"code":"context_length_exceeded"}}`
	readError := errors.New("body interrupted")
	for _, tc := range []struct {
		name   string
		status int
		body   string
		length int64
		err    error
		match  bool
	}{
		{"exact", 502, canonical, int64(len(canonical)), nil, true},
		{"oversize", 502, canonical + strings.Repeat(" ", 64*1024), -1, nil, false},
		{"short", 502, canonical, int64(len(canonical) + 1), nil, false},
		{"read error after valid JSON", 502, canonical, -1, readError, false},
		{"bad json", 400, canonical[:len(canonical)-1], -1, nil, false},
		{"success", 200, canonical, -1, nil, false},
		{"channel body limit", 413, canonical, -1, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := strings.NewReader(tc.body)
			body := &contextRejectionTestBody{Reader: source}
			if tc.err != nil {
				body.Reader = io.MultiReader(source, contextRejectionTestReadError{tc.err})
			}
			resp := &http.Response{StatusCode: tc.status, ContentLength: tc.length, Body: body}
			require.Equal(t, tc.match, peekUpstreamContextRejection(resp))
			if tc.status == 200 || tc.status == 413 {
				require.Same(t, body, resp.Body)
				require.Equal(t, len(tc.body), source.Len())
			}
			got, err := io.ReadAll(resp.Body)
			require.ErrorIs(t, err, tc.err)
			require.Equal(t, tc.body, string(got))
			require.NoError(t, resp.Body.Close())
			require.True(t, body.closed)
		})
	}
}

func TestContextRejectionEventStatus(t *testing.T) {
	for _, tc := range []struct {
		payload string
		want    int
	}{
		{`{"type":"error","error":{"code":"context_length_exceeded","status":502}}`, 502},
		{`{"type":"response.failed","response":{"error":{"message":"prompt is too long"}}}`, 400},
		{`{"type":"error","code":"context_length_exceeded","message":"Too many tokens"}`, 400},
		{`{"type":"error","status":429,"error":{"code":"context_length_exceeded"}}`, 0},
		{`{"type":"response.failed","response":{"error":{"message":"prompt is too long","status_code":502}}}`, 0},
		{`{"type":"response.completed","response":{"error":{"code":"context_length_exceeded"}}}`, 0},
		{`{"type":"error","input":{"code":"context_length_exceeded"},"error":{"message":"unavailable"}}`, 0},
	} {
		require.Equal(t, tc.want, contextRejectionEventStatus([]byte(tc.payload)), tc.payload)
	}
}
