package apicompat

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const chatPersonSchema = `{"type":"object","properties":{"name":{"type":"string"},"age":{"type":"integer"}},"required":["name","age"],"additionalProperties":false}`

func chatToAnthropicWire(t *testing.T, body string, opts ResponsesToAnthropicOptions) []byte {
	t.Helper()
	var req ChatCompletionsRequest
	require.NoError(t, json.Unmarshal([]byte(body), &req))
	bridge, err := ChatCompletionsToResponsesForAnthropic(&req)
	require.NoError(t, err)
	out, err := ResponsesToAnthropicRequestWithOptions(bridge, opts)
	require.NoError(t, err)
	wire, err := json.Marshal(out)
	require.NoError(t, err)
	return wire
}

func TestChatAnthropicStopSequencesAndPositiveMaxTokens(t *testing.T) {
	native := ResponsesToAnthropicOptions{NativeTarget: true}
	wire := chatToAnthropicWire(t, `{"model":"claude-opus-5-5","max_tokens":1,"stop":["END","\n\nUser:"],"messages":[{"role":"user","content":"hi"}]}`, native)
	require.Equal(t, int64(1), gjson.GetBytes(wire, "max_tokens").Int(), string(wire))
	require.Equal(t, `["END","\n\nUser:"]`, gjson.GetBytes(wire, "stop_sequences").Raw, string(wire))

	nonNative := chatToAnthropicWire(t, `{"model":"claude-opus-5-5","stop":["END"],"messages":[{"role":"user","content":"hi"}]}`, ResponsesToAnthropicOptions{})
	require.False(t, gjson.GetBytes(nonNative, "stop_sequences").Exists(), string(nonNative))
}

func TestChatAnthropicStructuredOutputAndAdaptiveThinking(t *testing.T) {
	native := ResponsesToAnthropicOptions{NativeTarget: true}
	strict := `{"type":"json_schema","json_schema":{"name":"person","strict":true,"schema":` + chatPersonSchema + `}}`
	wire := chatToAnthropicWire(t, `{"model":"claude-opus-4-8","max_tokens":2000,"reasoning_effort":"high","response_format":`+strict+`,"messages":[{"role":"user","content":"hi"}]}`, native)
	require.Equal(t, "adaptive", gjson.GetBytes(wire, "thinking.type").String(), string(wire))
	require.Equal(t, int64(0), gjson.GetBytes(wire, "thinking.budget_tokens").Int(), string(wire))
	require.Equal(t, "high", gjson.GetBytes(wire, "output_config.effort").String(), string(wire))
	require.JSONEq(t, chatPersonSchema, gjson.GetBytes(wire, "output_config.format.schema").Raw, string(wire))
}

func TestResponsesToChatCompletionsEmitsNullContentWhenToolOnly(t *testing.T) {
	resp := &ResponsesResponse{
		ID:     "resp_1",
		Model:  "gpt-5.6-sol",
		Status: "completed",
		Output: []ResponsesOutput{
			{Type: "function_call", CallID: "call_1", Name: "lookup", Arguments: `{"q":"a"}`},
		},
	}
	chat := ResponsesToChatCompletions(resp, "gpt-5.6-sol")
	wire, err := json.Marshal(chat)
	require.NoError(t, err)
	require.Equal(t, "null", gjson.GetBytes(wire, "choices.0.message.content").Raw, string(wire))
}

func TestAnthropicToResponsesPreservesMaxEffortForGPT56(t *testing.T) {
	req := &AnthropicRequest{
		Model:        "gpt-5.6-sol",
		MaxTokens:    1024,
		Messages:     []AnthropicMessage{{Role: "user", Content: json.RawMessage(`"Hello"`)}},
		OutputConfig: &AnthropicOutputConfig{Effort: "max"},
	}
	resp, err := AnthropicToResponses(req)
	require.NoError(t, err)
	require.NotNil(t, resp.Reasoning)
	require.Equal(t, "max", resp.Reasoning.Effort)
}
