package clientruntime

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestProviderContractsKeepExactToolArguments(t *testing.T) {
	const args = `{"ResourceID":9007199254740993,"decimal":0.123456789012345678901,"array":[9223372036854775807]}`
	claude := []byte(`{"temperature":null,"messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"unsigned"},{"type":"tool_use","id":"u","name":"lookup","input":` + args + `}]}]}`)
	gemini := []byte(`{"contents":[{"role":"model","parts":[{"functionCall":{"name":"lookup","args":` + args + `}}]}]}`)
	invocation := Invocation{Body: gemini, Model: "gemini", Credential: Credential{ID: "account", Metadata: map[string]any{"project_id": "project"}}}
	check := func(name string, raw []byte, err error) {
		t.Helper()
		if err != nil || !json.Valid(raw) || bytes.Contains(raw, []byte("unsigned")) {
			t.Fatalf("%s: %v %s", name, err, raw)
		}
		for _, want := range []string{`"ResourceID":9007199254740993`, "9223372036854775807", "0.123456789012345678901"} {
			if !bytes.Contains(raw, []byte(want)) {
				t.Errorf("%s lost %s: %s", name, want, raw)
			}
		}
	}
	out, err := applyClaudeMessagesContract(claude, "claude-sonnet-5-6", true)
	check("claude", out, err)
	out, err = applyGeminiCLIContract(invocation)
	check("gemini", out, err)
	out, _, err = applyAntigravityContract(invocation)
	check("antigravity", out, err)
	if _, err = applyClaudeMessagesContract(append(claude, []byte(" {}")...), "other", false); err == nil {
		t.Error("accepted trailing data")
	}
	if _, _, err = decodeGeminiEnvelopeSource(append(gemini, []byte(" {}")...)); err == nil {
		t.Error("accepted trailing Gemini data")
	}
}
