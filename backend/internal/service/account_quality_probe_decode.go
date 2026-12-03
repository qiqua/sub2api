package service

import (
	"bytes"
	"encoding/json"
	"mime"
	"strings"

	"github.com/tidwall/gjson"
)

// qualityNativeAnswer returns text only from the selected protocol's assistant
// output. Reasoning, tool calls, refusals and error messages are never answers.
func qualityNativeAnswer(path, model string, body []byte, contentType string, requireStream bool) (answer string, completed, clipped bool) {
	media, _, _ := mime.ParseMediaType(contentType)
	if media == "text/event-stream" {
		switch path {
		case qualityResponses, qualityCN, qualityGrok:
			return qualityResponsesStream(model, body)
		case qualityGemini:
			return qualityGeminiStream(model, body)
		}
		return "", false, false
	}
	if requireStream || (media != "application/json" && !strings.HasSuffix(media, "+json")) || !json.Valid(body) {
		return "", false, false
	}
	v := gjson.ParseBytes(body)
	if !v.IsObject() || v.Get("error").Type != gjson.Null || !qualityReportedModelMatches(model, v.Get("model")) {
		return "", false, false
	}
	switch path {
	case qualityResponses, qualityCN, qualityGrok:
		return qualityResponseText(v)
	case qualityMessages, qualityVertex, qualityBedrock:
		if v.Get("type").Str != "message" || v.Get("role").Str != "assistant" {
			return "", false, false
		}
		switch v.Get("stop_reason").Str {
		case "end_turn", "stop_sequence":
			return qualityTextParts(v.Get("content"), "text")
		case "max_tokens", "model_context_window_exceeded":
			return "", false, true
		}
	case qualityChat:
		choices := v.Get("choices").Array()
		if len(choices) != 1 || choices[0].Get("message.role").Str != "assistant" {
			return "", false, false
		}
		choice := choices[0]
		if choice.Get("finish_reason").Str == "length" {
			return "", false, true
		}
		if choice.Get("finish_reason").Str != "stop" || choice.Get("message.refusal").Type != gjson.Null || choice.Get("message.tool_calls").Type != gjson.Null || choice.Get("message.function_call").Type != gjson.Null {
			return "", false, false
		}
		text := choice.Get("message.content")
		return text.Str, text.Type == gjson.String, false
	}
	return "", false, false
}

func qualityTextParts(parts gjson.Result, kind string) (string, bool, bool) {
	if !parts.IsArray() {
		return "", false, false
	}
	var text strings.Builder
	for _, part := range parts.Array() {
		if part.Get("type").Str != kind || part.Get("text").Type != gjson.String {
			return "", false, false
		}
		chunk := part.Get("text").Str
		if len(chunk) > qualityAnswerLimit-text.Len() {
			return "", false, true
		}
		_, _ = text.WriteString(chunk)
	}
	return text.String(), text.Len() != 0, false
}

func qualityResponseText(v gjson.Result) (string, bool, bool) {
	if v.Get("error").Type != gjson.Null || v.Get("status").Str != "completed" || v.Get("incomplete_details").Type != gjson.Null {
		return "", false, v.Get("incomplete_details.reason").Str == "max_output_tokens"
	}
	if !v.Get("output").IsArray() {
		return "", false, false
	}
	var answer string
	for _, item := range v.Get("output").Array() {
		switch item.Get("type").Str {
		case "reasoning":
			continue
		case "message":
			if answer != "" || item.Get("role").Str != "assistant" || (item.Get("status").Exists() && item.Get("status").Str != "completed") {
				return "", false, false
			}
			text, ok, clipped := qualityTextParts(item.Get("content"), "output_text")
			if !ok || clipped {
				return "", false, clipped
			}
			answer = text
		default:
			return "", false, false
		}
	}
	return answer, answer != "", false
}

// qualityEvents consumes complete SSE records. An unterminated record at EOF
// is not dispatched, including a response.completed cut before its blank line.
func qualityEvents(body []byte, visit func(event string, data []byte) bool) bool {
	var event string
	var data []byte
	for len(body) > 0 {
		line, rest, ok := bytes.Cut(body, []byte{'\n'})
		if !ok {
			return false
		}
		body = rest
		line = bytes.TrimSuffix(line, []byte{'\r'})
		if len(line) == 0 {
			if len(data) > 0 && !visit(event, data) {
				return false
			}
			event, data = "", nil
			continue
		}
		key, value, _ := bytes.Cut(line, []byte{':'})
		value = bytes.TrimPrefix(value, []byte{' '})
		switch string(key) {
		case "event":
			event = string(value)
		case "data":
			if data == nil {
				// Cap the slice so appending a multiline field cannot overwrite body.
				data = value[:len(value):len(value)]
			} else {
				data = append(append(data, '\n'), value...)
			}
		}
	}
	return data == nil && event == ""
}

// Providers may omit the model or report the dated snapshot behind the
// requested alias. An explicitly different model is never quiz evidence.
func qualityReportedModelMatches(model string, reported gjson.Result) bool {
	if !reported.Exists() {
		return true
	}
	if reported.Str == model {
		return true
	}
	suffix, ok := strings.CutPrefix(reported.Str, model+"-")
	if !ok || len(suffix) != 10 {
		return false
	}
	for i := range len(suffix) {
		if i == 4 || i == 7 {
			if suffix[i] != '-' {
				return false
			}
		} else if suffix[i] < '0' || suffix[i] > '9' {
			return false
		}
	}
	return true
}

func qualityResponsesStream(model string, body []byte) (string, bool, bool) {
	var delta strings.Builder
	var answer, finalItem string
	var terminal, clipped, done bool
	ok := qualityEvents(body, func(event string, data []byte) bool {
		if bytes.Equal(data, []byte("[DONE]")) {
			if done || !terminal {
				return false
			}
			done = true
			return true
		}
		if terminal || !json.Valid(data) {
			return false
		}
		v := gjson.ParseBytes(data)
		kind := v.Get("type").Str
		if kind == "" || (event != "" && event != kind) || v.Get("error").Type != gjson.Null {
			return false
		}
		switch kind {
		case "response.output_text.delta":
			part := v.Get("delta")
			if part.Type != gjson.String {
				return false
			}
			if len(part.Str) > qualityAnswerLimit-delta.Len() {
				clipped = true
				return false
			}
			_, _ = delta.WriteString(part.Str)
		case "response.output_item.done":
			item := v.Get("item")
			if item.Get("type").Str == "reasoning" {
				return true
			}
			if finalItem != "" || item.Get("type").Str != "message" || item.Get("role").Str != "assistant" || item.Get("status").Str != "completed" {
				return false
			}
			var complete bool
			finalItem, complete, clipped = qualityTextParts(item.Get("content"), "output_text")
			return complete
		case "response.completed":
			r := v.Get("response")
			if !qualityReportedModelMatches(model, r.Get("model")) {
				return false
			}
			answer, terminal, clipped = qualityResponseText(r)
			if !terminal && finalItem != "" && r.Get("status").Str == "completed" && r.Get("error").Type == gjson.Null && r.Get("incomplete_details").Type == gjson.Null && (!r.Get("output").Exists() || r.Get("output").Raw == "[]") {
				answer, terminal = finalItem, true
			}
			if finalItem != "" && finalItem != answer {
				return false
			}
			if delta.Len() > 0 && delta.String() != answer {
				return false
			}
			return terminal
		case "response.incomplete":
			clipped = v.Get("response.incomplete_details.reason").Str == "max_output_tokens"
			return false
		case "error", "response.failed", "response.cancelled", "response.refusal.delta", "response.refusal.done":
			return false
		default:
			return strings.HasPrefix(kind, "response.")
		}
		return true
	})
	return answer, ok && terminal, clipped
}

func qualityGeminiStream(model string, body []byte) (string, bool, bool) {
	var text strings.Builder
	var terminal, clipped bool
	ok := qualityEvents(body, func(event string, data []byte) bool {
		if terminal || (event != "" && event != "message") || !json.Valid(data) {
			return false
		}
		v := gjson.ParseBytes(data)
		if v.Get("error").Type != gjson.Null {
			return false
		}
		if wrapped := v.Get("response"); wrapped.IsObject() {
			v = wrapped
		}
		candidates := v.Get("candidates").Array()
		if !qualityReportedModelMatches(model, v.Get("modelVersion")) || v.Get("error").Type != gjson.Null || v.Get("promptFeedback.blockReason").Exists() || len(candidates) != 1 {
			return false
		}
		c := candidates[0]
		if c.Get("index").Int() != 0 || (c.Get("content.role").Exists() && c.Get("content.role").Str != "model") {
			return false
		}
		for _, part := range c.Get("content.parts").Array() {
			if part.Get("thought").Bool() {
				continue
			}
			chunk := part.Get("text")
			if chunk.Type != gjson.String {
				return false
			}
			if len(chunk.Str) > qualityAnswerLimit-text.Len() {
				clipped = true
				return false
			}
			_, _ = text.WriteString(chunk.Str)
		}
		switch c.Get("finishReason").Str {
		case "STOP":
			terminal = true
		case "MAX_TOKENS":
			clipped = true
			return false
		case "":
		default:
			return false
		}
		return true
	})
	return text.String(), ok && terminal && text.Len() > 0, clipped
}
