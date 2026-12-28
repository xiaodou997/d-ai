package formats

import (
	"strings"
	"testing"
)

func TestGeminiPartialUsageAtClaudeFinish(t *testing.T) {
	out := string(pumpStream(t, newGeminiProvider("model"), newClaudeEmitter(), []string{
		`data: {"response":{"usageMetadata":{"promptTokenCount":18,"cachedContentTokenCount":2}}}`,
		`data: {"candidates":[{"content":{"parts":[{"text":"hello"}]}}],"usageMetadata":{"candidatesTokenCount":2,"thoughtsTokenCount":1}}`,
		`data: {"candidates":[{"finishReason":"STOP"}],"usageMetadata":{"candidatesTokenCount":5}}`,
	}))
	for _, want := range []string{`"input_tokens":16`, `"cache_read_input_tokens":2`, `"output_tokens":6`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s: %s", want, out)
		}
	}
}

func TestClaudeHistoryOnlyReplaysSupportedThinking(t *testing.T) {
	body := []byte(`{"input":[{"role":"assistant","content":[{"type":"reasoning","text":"unsigned"},{"type":"output_text","text":"answer"}]},{"role":"user","content":"go on"}]}`)
	out, err := ConvertRequest(FormatOpenAIResponses, FormatClaudeMessages, body, "claude-sonnet-5-6", false)
	if err != nil || strings.Contains(string(out), "unsigned") || !strings.Contains(string(out), "answer") || !strings.Contains(string(out), "go on") {
		t.Fatalf("%v %s", err, out)
	}
	signed := []byte(`{"messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"kept","signature":"test-mark"},{"type":"text","text":"answer"}]}]}`)
	raw, err := ConvertRequest(FormatClaudeMessages, FormatClaudeMessages, signed, "claude-sonnet-5-6", false)
	if err != nil || !strings.Contains(string(raw), "test-mark") {
		t.Fatalf("lost signed history %v %s", err, raw)
	}
}

func TestChatAudioAndSiblingTextSurviveConversion(t *testing.T) {
	for _, dst := range []FormatID{FormatOpenAIResponses, FormatGeminiGenerate, FormatClaudeMessages} {
		raw, err := ConvertRequest(FormatOpenAIChat, dst, []byte(`{"messages":[{"role":"user","content":[{"type":"text","text":"transcribe"},{"type":"input_audio","input_audio":{"format":"wav","data":"YXVkaW8="}}]}]}`), "model", false)
		if err != nil || !strings.Contains(string(raw), "YXVkaW8=") || !strings.Contains(string(raw), "transcribe") {
			t.Fatalf("%s: %v %s", dst, err, raw)
		}
	}
}

func TestResponsesSummaryPartsStaySeparated(t *testing.T) {
	const snapshot = `{"output":[{"type":"reasoning","summary":[{"type":"summary_text","text":"one"},{"type":"summary_text","text":"two"}]},{"type":"message","content":[{"type":"output_text","text":"ok"}]}]}`
	converted, err := ConvertResponse(FormatOpenAIResponses, FormatOpenAIChat, []byte(snapshot))
	if err != nil || !strings.Contains(string(converted), `"reasoning_content":"one\n\ntwo"`) {
		t.Fatalf("%v %s", err, converted)
	}
	provider := newResponsesProvider("model")
	lines := []string{
		`data: {"type":"response.reasoning_summary_text.delta","summary_index":0,"delta":"one"}`,
		`data: {"type":"response.reasoning_summary_text.done","summary_index":0,"text":"one"}`,
		`data: {"type":"response.reasoning_summary_text.delta","summary_index":1,"delta":"two"}`,
		`data: {"type":"response.reasoning_summary_part.done","summary_index":1,"part":{"type":"summary_text","text":"two"}}`,
		`data: {"type":"response.completed","response":` + snapshot + "}",
	}
	var reasoning strings.Builder
	for _, line := range lines {
		frames, err := provider.PushLine([]byte(line))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range frames {
			if f.Event == EvReasoningDelta {
				reasoning.WriteString(f.Text)
			}
		}
	}
	if reasoning.String() != "one\n\ntwo" {
		t.Fatalf("summary=%q", reasoning.String())
	}
}
