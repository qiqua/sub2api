package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service/basispoints"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func (s *OpenAIGatewayService) finishExcelBPS(ctx context.Context, c *gin.Context, resp *http.Response, plan *excelBPSConversion, result *OpenAIForwardResult, compact bool) (*OpenAIForwardResult, error) {
	converted := plan.stream(ctx, resp.Body)
	defer func() { _ = converted.Close() }()
	// Compact clients receive a validated window as a unit. An ordinary
	// Responses stream can deliver converted items as they become available.
	stream := result.Stream && !compact
	started := time.Now()
	limited := &io.LimitedReader{R: converted, N: basispoints.MaxProtocolBodyBytes + 1}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 64<<10), 16<<20)
	failure := func(err error) (*OpenAIForwardResult, error) {
		if snapshot := plan.usage.Load(); snapshot != nil {
			// The correction reader can observe usage that never becomes a
			// downstream frame, e.g. when cancellation interrupts a hidden turn.
			raw, marshalErr := json.Marshal(*snapshot)
			if marshalErr == nil {
				if usage, ok := openAIUsageFromGJSON(gjson.ParseBytes(raw)); ok {
					result.Usage = usage
				}
			}
		}
		if ctx.Err() != nil {
			err = ctx.Err()
			result.ClientDisconnect = err == context.Canceled
		}
		result.WebSearchCalls = int(plan.searchCalls.Load())
		if !openAIUsageHasTokens(&result.Usage) && result.WebSearchCalls == 0 {
			return nil, err
		}
		return result, err
	}
	for scanner.Scan() {
		if limited.N == 0 {
			return failure(&excelBPSStatusError{502, "basispoints_response_too_large"})
		}
		line := scanner.Bytes()
		payload, ok := bytes.CutPrefix(line, []byte("data: "))
		if !ok {
			continue
		}
		kind := gjson.GetBytes(payload, "type").String()
		s.parseSSEUsageBytesWithType(payload, kind, &result.Usage)
		if result.FirstTokenMs == nil && (kind == "response.output_text.delta" || kind == "response.output_item.added") {
			ms := int(time.Since(started).Milliseconds())
			result.FirstTokenMs = &ms
		}
		response := gjson.GetBytes(payload, "response")
		switch kind {
		case "error", "response.failed", "response.cancelled", "response.incomplete":
			result.UpstreamTerminalEvent = kind
			if status := plan.correctionFailure.Load(); status != nil {
				return failure(status)
			}
			if f := basispoints.ParseNormalizedUpstreamFailure(payload); f != nil {
				setOpsUpstreamError(c, resp.StatusCode, f.Code, "")
				if f.Code == contextRejectionCode && f.Status == 400 {
					writeContextRejection(c, resp.StatusCode, "responses")
					return failure(ErrUpstreamContextRejection)
				}
				if f.Search != nil {
					writeExcelBPSSearchFailure(c, f, response, gjson.GetBytes(payload, "sequence_number").Int())
				}
				return failure(&excelBPSStatusError{f.Status, f.Code})
			}
			return failure(&excelBPSStatusError{502, "basispoints_protocol_error"})
		case "response.completed":
			if !response.IsObject() || response.Get("status").String() != "completed" {
				return failure(&excelBPSStatusError{502, "basispoints_invalid_completion"})
			}
			if compact {
				var window map[string]any
				if err := json.Unmarshal([]byte(response.Raw), &window); err != nil {
					return failure(&excelBPSStatusError{502, "basispoints_invalid_compaction"})
				}
				if _, _, err := basispoints.CompactWindow(window); err != nil {
					return failure(&excelBPSStatusError{502, "basispoints_invalid_compaction"})
				}
			}
			result.ResponseID = response.Get("id").String()
			result.UpstreamResponseModel = response.Get("model").String()
			result.UpstreamResponseServiceTier = normalizeObservedOpenAIServiceTier(response.Get("service_tier").String())
			result.UpstreamTerminalEvent = kind
			result.WebSearchCalls = int(plan.searchCalls.Load())
		}
		if stream {
			if !c.Writer.Written() {
				c.Header("Content-Type", "text/event-stream")
				c.Header("Cache-Control", "no-cache")
				c.Header("X-Accel-Buffering", "no")
			}
			// The bridge owns JSON framing. Use data-only SSE so untrusted event
			// type values never become control lines in the downstream stream.
			if _, err := c.Writer.Write(line); err != nil {
				result.ClientDisconnect = true
				return failure(context.Canceled)
			}
			if _, err := c.Writer.WriteString("\n\n"); err != nil {
				result.ClientDisconnect = true
				return failure(context.Canceled)
			}
			c.Writer.Flush()
		}
		if kind == "response.completed" {
			if !stream {
				raw := []byte(response.Raw)
				if !compact || !writeOpenAICompactSSEBridge(c, http.StatusOK, raw) {
					c.Data(http.StatusOK, "application/json", raw)
				}
			}
			return result, nil
		}
	}
	if ctx.Err() != nil {
		result.ClientDisconnect = ctx.Err() == context.Canceled
		return failure(ctx.Err())
	}
	if scanErr := scanner.Err(); scanErr != nil {
		if errors.Is(scanErr, bufio.ErrTooLong) {
			return failure(&excelBPSStatusError{502, "basispoints_response_too_large"})
		}
		if errors.Is(scanErr, basispoints.ErrStreamProgressTimeout) {
			return failure(&excelBPSStatusError{504, "basispoints_stream_timeout"})
		}
		return failure(&excelBPSStatusError{502, "basispoints_stream_incomplete"})
	}
	return failure(&excelBPSStatusError{502, "basispoints_stream_incomplete"})
}

// Only the bridge's allowlisted search diagnostics cross the HTTP boundary.
func writeExcelBPSSearchFailure(c *gin.Context, f *basispoints.UpstreamFailure, response gjson.Result, sequence int64) {
	StopOpenAICompactSSEKeepaliveCommitted(c)
	MarkResponseCommitted(c)
	if !gatewaySSEStarted(c) {
		c.JSON(f.Status, gin.H{"error": f.Details()})
		return
	}
	MarkOpsStreamError(c, f.Type, f.Message, f.Status)
	failed := gin.H{"id": response.Get("id").String(), "object": "response", "created_at": time.Now().Unix(), "status": "failed", "error": f.Details(), "output": []any{}}
	if usage := response.Get("usage"); usage.IsObject() {
		failed["usage"] = json.RawMessage(usage.Raw)
	}
	raw, err := json.Marshal(gin.H{"type": "response.failed", "sequence_number": sequence, "response": failed})
	if err == nil {
		_, _ = c.Writer.WriteString("event: response.failed\ndata: ")
		_, _ = c.Writer.Write(raw)
		_, _ = c.Writer.WriteString("\n\n")
		c.Writer.Flush()
	}
}
