package formats

import (
	"strings"
	"testing"
)

func TestRefusalConversion(t *testing.T) {
	for _, tc := range []struct {
		name     string
		src, dst FormatID
		body     string
		want     []string
	}{
		{"responses", FormatOpenAIResponses, FormatClaudeMessages, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"before"},{"type":"refusal","refusal":"cannot comply"}]}]}`, []string{"before", "cannot comply", `"stop_reason":"refusal"`}},
		{"filter", FormatOpenAIResponses, FormatClaudeMessages, `{"status":"incomplete","incomplete_details":{"reason":"content_filter"},"output":[]}`, []string{`"stop_reason":"refusal"`}},
		{"empty", FormatOpenAIResponses, FormatClaudeMessages, `{"output":[{"type":"message","content":[{"type":"refusal","refusal":""}]}]}`, []string{`"stop_reason":"refusal"`}},
		{"chat", FormatOpenAIChat, FormatClaudeMessages, `{"choices":[{"message":{"role":"assistant","content":null,"refusal":"cannot comply"},"finish_reason":"stop"}]}`, []string{"cannot comply", `"stop_reason":"refusal"`}},
		{"claude", FormatClaudeMessages, FormatOpenAIResponses, `{"type":"message","content":[{"type":"text","text":"cannot comply"}],"stop_reason":"refusal"}`, []string{"cannot comply", `"status":"incomplete"`, `"reason":"content_filter"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ConvertResponse(tc.src, tc.dst, []byte(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.want {
				if !strings.Contains(string(got), want) {
					t.Errorf("missing %q: %s", want, got)
				}
			}
		})
	}
}

func TestRefusalStreamingConversion(t *testing.T) {
	for _, tc := range []struct {
		name  string
		src   FormatID
		lines []string
	}{
		{"snapshots", FormatOpenAIResponses, []string{
			`data: {"type":"response.output_text.delta","delta":"preface"}`,
			`data: {"type":"response.refusal.delta","delta":"cannot "}`,
			`data: {"type":"response.refusal.done","refusal":"cannot comply"}`,
			`data: {"type":"response.content_part.done","part":{"type":"refusal","refusal":"cannot comply"}}`,
			`data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"preface"},{"type":"refusal","refusal":"cannot comply"}]}]}}`,
		}},
		{"terminal", FormatOpenAIResponses, []string{
			`data: {"type":"response.output_text.delta","delta":"preface"}`,
			`data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","content":[{"type":"refusal","refusal":"cannot comply"}]}]}}`,
		}},
		{"chat", FormatOpenAIChat, []string{
			`data: {"choices":[{"delta":{"content":"preface"}}]}`,
			`data: {"choices":[{"delta":{"refusal":"cannot comply"},"finish_reason":"stop"}]}`,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider, err := NewStreamProvider(tc.src, "model")
			if err != nil {
				t.Fatal(err)
			}
			output := string(pumpStream(t, provider, newClaudeEmitter(), tc.lines))
			for _, s := range []string{"preface", "cannot", "comply", `"stop_reason":"refusal"`} {
				if strings.Count(output, s) != 1 {
					t.Errorf("expected %q once in %s", s, output)
				}
			}
		})
	}
	result := string(pumpStream(t, newClaudeProvider("model"), newResponsesEmitter(), []string{
		`data: {"type":"message_start","message":{"id":"m","model":"model"}}`,
		`data: {"type":"message_delta","delta":{"stop_reason":"refusal"}}`,
		`data: {"type":"message_stop"}`,
	}))
	if !strings.Contains(result, "response.incomplete") || !strings.Contains(result, `"reason":"content_filter"`) || strings.Contains(result, "response.completed") {
		t.Fatalf("unexpected terminal: %s", result)
	}
}
