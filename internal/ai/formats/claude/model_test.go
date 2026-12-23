package claude

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestOmitNullSamplingFieldsOnlyForRoutedClaude56(t *testing.T) {
	body := []byte(`{"model":"public-alias","temperature":null,"top_p":0,"top_k":null,"metadata":{"temperature":null},"messages":[{"role":"user","content":"hello"}]}`)
	for _, model := range []string{"claude-opus-5-6", "claude-sonnet-5-6", "global.anthropic.claude-opus-5-6"} {
		out, err := OmitNullSamplingFields(body, model)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]json.RawMessage
		if err := json.Unmarshal(out, &doc); err != nil {
			t.Fatal(err)
		}
		if doc["temperature"] != nil || doc["top_k"] != nil || string(doc["top_p"]) != "0" || string(doc["metadata"]) != `{"temperature":null}` {
			t.Fatalf("%s: %s", model, out)
		}
	}
	out, err := OmitNullSamplingFields(body, "unrelated-claude-opus-5-6")
	if err != nil || !bytes.Equal(out, body) {
		t.Fatalf("unrelated changed: %s, %v", out, err)
	}
}
