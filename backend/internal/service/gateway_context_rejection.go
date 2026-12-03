package service

import (
	"bufio"
	"io"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func markContextRejection(c *gin.Context, upstreamStatus int) {
	if c == nil {
		return
	}
	MarkOpsRequestScopedError(c, "invalid_request_error")
	c.Set(OpsContextRejectionKey, true)
	setOpsUpstreamError(c, upstreamStatus, contextRejectionCode, "")
}

// writeContextRejection chooses the envelope from the downstream protocol and
// the actual wire state. A heartbeat can commit HTTP 200 before any model output.
func writeContextRejection(c *gin.Context, upstreamStatus int, protocol string) {
	if c == nil || c.Writer == nil {
		return
	}
	StopOpenAICompactSSEKeepaliveCommitted(c)
	markContextRejection(c, upstreamStatus)
	MarkResponseCommitted(c)
	const typ = "invalid_request_error"
	payload := gin.H{"error": gin.H{"type": typ, "code": contextRejectionCode, "message": contextRejectionMessage}}
	if protocol == "messages" {
		payload["type"] = "error"
	}
	if !c.Writer.Written() {
		c.Header("Content-Type", "application/json; charset=utf-8")
		c.JSON(http.StatusBadRequest, payload)
		return
	}
	if !gatewaySSEStarted(c) {
		return
	}
	MarkOpsStreamErrorValue(c, OpsStreamError{ErrType: typ, Code: contextRejectionCode, Message: contextRejectionMessage,
		IntendedStatus: http.StatusBadRequest, RequestScoped: true})
	switch protocol {
	case "messages":
		c.SSEvent("error", payload)
		c.Writer.Flush()
	case "chat":
		_, _ = io.WriteString(c.Writer, buildChatStreamErrorSSE(contextRejectionCode, contextRejectionMessage)+"data: [DONE]\n\n")
		c.Writer.Flush()
	case "responses":
		writeOpenAICompactSSEFailureEvent(c, http.StatusBadRequest, typ, contextRejectionCode, contextRejectionMessage)
	}
}

// Pass normal Messages frames through immediately. Hold a possible error until
// its blank-line delimiter: even writing `event: error` would commit HTTP 200.
// Both callers use newBoundedSSESplit, which limits frame bytes and line count.
func scanAnthropicPassthroughSSE(scanner *bufio.Scanner, lastReadAt *int64, send func(string) bool) (int, error) {
	var pending []string
	var passthrough bool
	replay := func() bool {
		for _, line := range pending {
			if !send(line) {
				return false
			}
		}
		clear(pending)
		pending = pending[:0]
		return true
	}
	for scanner.Scan() {
		atomic.StoreInt64(lastReadAt, time.Now().UnixNano())
		line := scanner.Text()
		if !passthrough && line != "" {
			// A named non-error event or a typed non-error payload can use the
			// original line relay, including its incremental usage observation.
			if name, ok := extractOpenAISSEEventLine(line); ok {
				passthrough = name != "error"
			} else if data, ok := extractAnthropicSSEDataLine(line); ok {
				typ := gjson.Get(data, "type").Str
				passthrough = typ != "" && typ != "error" || data == "[DONE]"
			}
			if !passthrough {
				pending = append(pending, line)
				continue
			}
		}
		if len(pending) != 0 {
			if line == "" {
				var frame openAICompatSSEFrameParser
				for _, part := range pending {
					frame.AddLine(part)
				}
				if event, ok := frame.Finish(); ok && (event.EventType == "" || event.EventType == "error") && len(event.Data) <= upstreamContextEvidenceLimit {
					if status := contextRejectionEventStatus([]byte(event.Data), event.EventType); status != 0 {
						return status, nil
					}
				}
			}
			if !replay() {
				return 0, nil
			}
		}
		if !send(line) {
			return 0, nil
		}
		if line == "" {
			passthrough = false
		}
	}
	// An unterminated frame is not complete rejection evidence.
	replay()
	return 0, scanner.Err()
}
