package service

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
)

const (
	upstreamContextEvidenceLimit = 64 << 10
	contextRejectionCode         = "context_length_exceeded"
	contextRejectionMessage      = "Input exceeds the model context window. Shorten or compact the conversation and try again."
)

// ErrUpstreamContextRejection ends forwarding after rendering a request-scoped error.
var ErrUpstreamContextRejection = errors.New("upstream rejected the request context length")

func contextRejectionStatusEligible(status int) bool {
	return status == http.StatusBadRequest || status == http.StatusUnprocessableEntity || status == http.StatusBadGateway
}

// IsUpstreamContextRejection classifies a complete HTTP error body. A caller
// that encountered a read error or only captured a prefix must leave it unclassified.
func IsUpstreamContextRejection(status int, body []byte) bool {
	return contextRejectionStatusEligible(status) && len(body) <= upstreamContextEvidenceLimit &&
		gjson.ValidBytes(body) && matchesContextRejectionFields(status, body, false)
}

func matchesContextRejectionFields(status int, body []byte, flatEvent bool) bool {
	for _, prefix := range []string{"error.", "response.error.", ""} {
		if prefix == "" && !flatEvent {
			break
		}
		for _, name := range []string{"code", "type", "message"} {
			v := gjson.GetBytes(body, prefix+name)
			if v.Type != gjson.String {
				continue
			}
			text := strings.ToLower(v.Str)
			if strings.Contains(text, contextRejectionCode) {
				return true
			}
			if status != http.StatusBadGateway && (strings.Contains(text, "prompt is too long") ||
				strings.Contains(text, "maximum prompt length") || strings.Contains(text, "request payload is too large") ||
				isOpenAIContextWindowError(text, nil)) {
				return true
			}
		}
	}
	return false
}

// Error frames may carry an explicit status even inside a successful HTTP
// envelope. On a status-less frame the provider's structured error can stand
// on its own. Completed responses and conflicting status fields are ambiguous.
func contextRejectionEventStatus(payload []byte, wireEventType ...string) int {
	if len(payload) > upstreamContextEvidenceLimit || !gjson.ValidBytes(payload) {
		return 0
	}
	field := gjson.GetBytes(payload, "type")
	typ := field.Str
	if !field.Exists() && len(wireEventType) != 0 {
		typ = wireEventType[0]
	}
	if typ != "error" && typ != "response.failed" {
		return 0
	}
	status := 0
	for _, path := range openAIStreamErrorStatusPaths {
		field := gjson.GetBytes(payload, path)
		if !field.Exists() || field.Type == gjson.Null {
			continue
		}
		n, err := strconv.Atoi(field.String())
		if err != nil || !contextRejectionStatusEligible(n) || (status != 0 && status != n) {
			return 0
		}
		status = n
	}
	if status == 0 {
		status = http.StatusBadRequest
	}
	if matchesContextRejectionFields(status, payload, field.Str == "error") {
		return status
	}
	return 0
}

func isContextRejectionEvent(payload []byte) bool { return contextRejectionEventStatus(payload) != 0 }

// peekUpstreamContextRejection only inspects eligible error responses. Replay
// the bytes and any read error so the ordinary failure path still sees both.
func peekUpstreamContextRejection(resp *http.Response) bool {
	if resp == nil || resp.Body == nil || !contextRejectionStatusEligible(resp.StatusCode) || resp.ContentLength > upstreamContextEvidenceLimit {
		return false
	}
	original := resp.Body
	body, err := io.ReadAll(io.LimitReader(original, upstreamContextEvidenceLimit+1))
	var replay io.Reader = bytes.NewReader(body)
	if err != nil {
		replay = io.MultiReader(replay, &contextRejectionReadError{err: err})
	}
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(replay, original), original}
	return err == nil && (resp.ContentLength <= 0 || int64(len(body)) == resp.ContentLength) && IsUpstreamContextRejection(resp.StatusCode, body)
}

type contextRejectionReadError struct{ err error }

func (e *contextRejectionReadError) Read([]byte) (int, error) {
	err := e.err
	e.err = io.EOF
	return 0, err
}
