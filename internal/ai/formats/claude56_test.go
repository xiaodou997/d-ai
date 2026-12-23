package formats

import (
	"encoding/json"
	"testing"
)

func TestClaude56CrossProtocolAdaptiveThinking(t *testing.T) {
	for _, model := range []string{"claude-opus-5-6", "claude-sonnet-5-6"} {
		for _, effort := range []string{"low", "medium", "high", "xhigh", "max"} {
			body := []byte(`{"model":"public-alias","messages":[{"role":"user","content":"hello"}],"temperature":null,"top_p":null,"top_k":null,"reasoning_effort":"` + effort + `"}`)
			out, err := ConvertRequest(FormatOpenAIChat, FormatClaudeMessages, body, model, true)
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]json.RawMessage
			if err := json.Unmarshal(out, &doc); err != nil {
				t.Fatal(err)
			}
			if string(doc["thinking"]) != `{"type":"adaptive"}` || string(doc["output_config"]) != `{"effort":"`+effort+`"}` {
				t.Fatalf("%s/%s: %s", model, effort, out)
			}
			for _, key := range []string{"temperature", "top_p", "top_k"} {
				if _, has := doc[key]; has {
					t.Fatalf("null %s was emitted: %s", key, out)
				}
			}
		}
	}
	// Older models still receive budget-based thinking; explicit zero sampling
	// is not silently discarded as if it were null.
	out, err := ConvertRequest(FormatOpenAIChat, FormatClaudeMessages, []byte(`{"messages":[{"role":"user","content":"hello"}],"temperature":0,"reasoning_effort":"high"}`), "claude-opus-4-6", false)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	if string(doc["temperature"]) != "0" || string(doc["thinking"]) != `{"budget_tokens":4096,"type":"enabled"}` {
		t.Fatalf("legacy request changed: %s", out)
	}
}

func TestNullNumericFieldIsAbsentNotZero(t *testing.T) {
	for _, raw := range []json.RawMessage{nil, []byte("null"), []byte(" null ")} {
		if _, ok := asFloat(raw); ok {
			t.Fatalf("accepted null as number: %q", raw)
		}
		if _, ok := asUint(raw); ok {
			t.Fatalf("accepted null as unsigned integer: %q", raw)
		}
	}
	if got, ok := asFloat([]byte("0")); !ok || got != 0 {
		t.Fatal("explicit zero must be preserved")
	}
}
