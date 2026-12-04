package service

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const manualTextProbeMaxTokens = 8192

func manualProbeActive(c *gin.Context) bool {
	return c != nil && c.Request != nil && manualChallengeFromContext(c.Request.Context()) != nil
}

func claudeAccountProbePayload(ctx context.Context, model string) (map[string]any, error) {
	run := manualChallengeFromContext(ctx)
	if run == nil {
		return createTestPayload(model)
	}
	payload, err := createPelicanClaudeTestPayload(model, run.prompt)
	if err != nil {
		return nil, err
	}
	payload["max_tokens"] = manualTextProbeMaxTokens
	return payload, nil
}

func completeAnthropicStop(reason string) bool {
	return reason == "end_turn" || reason == "stop_sequence"
}

func (s *AccountTestService) processManualTextStream(c *gin.Context, body io.Reader, protocol string) error {
	err := readManualTextStream(body, protocol, func(text string) {
		s.sendEvent(c, TestEvent{Type: "content", Text: text})
	})
	if err != nil {
		return s.sendErrorAndEnd(c, err.Error())
	}
	s.sendEvent(c, TestEvent{Type: "test_complete", Success: true})
	return nil
}

// A protocol completion is required even if a partial answer already matches.
// Only visible text from the first candidate is eligible for grading.
func readManualTextStream(body io.Reader, protocol string, emit func(string)) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	finished := false
	seenDelta := false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			if protocol == APIProtocolChatCompletions && finished {
				return nil
			}
			return errors.New("challenge stream ended before a complete answer")
		}
		if !gjson.Valid(data) {
			return errors.New("invalid JSON in challenge stream")
		}
		frame := gjson.Parse(data)
		if frame.Get("error").Type != gjson.Null || frame.Get("type").String() == "error" {
			return errors.New("upstream returned a challenge stream error")
		}
		switch protocol {
		case APIProtocolAnthropic:
			switch frame.Get("type").String() {
			case "content_block_delta":
				if text := frame.Get("delta.text"); text.Type == gjson.String {
					emit(text.Str)
				}
			case "message_delta":
				if reason := frame.Get("delta.stop_reason").String(); reason != "" && !completeAnthropicStop(reason) {
					return fmt.Errorf("incomplete Anthropic answer (%s)", reason)
				}
			case "message_stop":
				return nil
			}
		case APIProtocolResponses:
			switch frame.Get("type").String() {
			case "response.output_text.delta":
				if text := frame.Get("delta"); text.Type == gjson.String {
					seenDelta = true
					emit(text.Str)
				}
			case "response.failed", "response.incomplete":
				return errors.New("upstream returned an incomplete response")
			case "response.done", "response.completed":
				if status := frame.Get("response.status").String(); status != "" && status != "completed" {
					return fmt.Errorf("incomplete Responses answer (%s)", status)
				}
				if frame.Get("response.error").IsObject() || frame.Get("response.incomplete_details").IsObject() {
					return errors.New("upstream returned an incomplete response")
				}
				if !seenDelta {
					frame.Get("response.output").ForEach(func(_, item gjson.Result) bool {
						if item.Get("type").String() == "message" && item.Get("role").String() == "assistant" {
							item.Get("content").ForEach(func(_, part gjson.Result) bool {
								if text := part.Get("text"); part.Get("type").String() == "output_text" && text.Type == gjson.String {
									emit(text.Str)
								}
								return true
							})
						}
						return true
					})
				}
				return nil
			}
		case APIProtocolChatCompletions:
			choice := frame.Get("choices.0")
			if choice.Get("index").Int() != 0 {
				continue
			}
			text := choice.Get("delta.content")
			if text.Type != gjson.String {
				text = choice.Get("message.content")
			}
			if text.Type == gjson.String {
				emit(text.Str)
			}
			if reason := choice.Get("finish_reason").String(); reason != "" {
				if reason != "stop" {
					return fmt.Errorf("incomplete chat answer (%s)", reason)
				}
				finished = true
			}
		case PlatformGemini:
			if wrapped := frame.Get("response"); wrapped.IsObject() {
				frame = wrapped
			}
			if frame.Get("error").Type != gjson.Null || frame.Get("promptFeedback.blockReason").Str != "" {
				return errors.New("upstream rejected the Gemini challenge")
			}
			candidate := frame.Get("candidates.0")
			if candidate.Get("index").Int() != 0 {
				continue
			}
			candidate.Get("content.parts").ForEach(func(_, part gjson.Result) bool {
				if text := part.Get("text"); !part.Get("thought").Bool() && text.Type == gjson.String {
					emit(text.Str)
				}
				return true
			})
			if reason := candidate.Get("finishReason").String(); reason != "" {
				if reason != "STOP" {
					return fmt.Errorf("incomplete Gemini answer (%s)", reason)
				}
				return nil
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("challenge stream read failed: %w", err)
	}
	if finished {
		return nil
	}
	return errors.New("challenge stream ended before a complete answer")
}
