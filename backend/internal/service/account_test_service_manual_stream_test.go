//go:build unit

package service

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestManualTextStreamRequiresCompleteAnswer(t *testing.T) {
	const anthropicText = `{"type":"content_block_delta","delta":{"text":"17"}}`
	const responsesText = `{"type":"response.output_text.delta","delta":"17"}`
	const geminiText = `{"response":{"candidates":[{"content":{"parts":[{"thought":true,"text":"hidden"},{"text":"17"}]}}]}}`
	for _, tc := range []struct {
		name, protocol string
		frames         []string
		want           string
		complete       bool
	}{
		{"anthropic EOF", APIProtocolAnthropic, []string{anthropicText}, "17", false},
		{"anthropic max tokens", APIProtocolAnthropic, []string{anthropicText, `{"type":"message_delta","delta":{"stop_reason":"max_tokens"}}`, `{"type":"message_stop"}`}, "17", false},
		{"anthropic complete", APIProtocolAnthropic, []string{anthropicText, `{"type":"message_stop"}`}, "17", true},
		{"responses incomplete", APIProtocolResponses, []string{responsesText, `{"type":"response.done","response":{"status":"incomplete"}}`}, "17", false},
		{"responses complete", APIProtocolResponses, []string{responsesText, `{"type":"response.completed"}`}, "17", true},
		{"chat filtered", APIProtocolChatCompletions, []string{`{"choices":[{"delta":{"content":"17"},"finish_reason":"content_filter"}]}`, "[DONE]"}, "17", false},
		{"chat complete", APIProtocolChatCompletions, []string{`{"choices":[{"delta":{"content":"17"},"finish_reason":"stop"}]}`}, "17", true},
		{"gemini EOF", PlatformGemini, []string{geminiText}, "17", false},
		{"gemini complete", PlatformGemini, []string{geminiText, `{"response":{"candidates":[{"finishReason":"STOP"}]}}`}, "17", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := "data: " + strings.Join(tc.frames, "\n\ndata: ") + "\n\n"
			var answer strings.Builder
			err := readManualTextStream(strings.NewReader(stream), tc.protocol, func(text string) { _, _ = answer.WriteString(text) })
			require.Equal(t, tc.want, answer.String())
			if tc.complete {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}
