package clientruntime

import (
	"encoding/json"
	"testing"

	"xiaodou/dai/internal/ai/domain"
)

func TestCodexExplicitPlaceholdersAndScopedCacheMarkers(t *testing.T) {
	body := []byte(`{"model":"alias","prompt_cache_breakpoint":true,"max_tool_calls":3,"tool_choice":"none","input":[{"role":"user","prompt_cache_breakpoint":true,"content":[{"type":"input_text","text":"hi","prompt_cache_breakpoint":true}]}],"tools":[null,{"type":null},{"type":""},{"type":"none"},{"type":"NULL"},{"type":"function","name":"example","parameters":{"type":"object","properties":{"prompt_cache_breakpoint":{"type":"string"}}}}]}`)
	out, err := applyCodexResponsesContract(body, "gpt-6.3-astra", true, OperationResponses, domain.ServiceTier(""))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	if _, has := doc["max_tool_calls"]; has {
		t.Fatal("function-only max_tool_calls should not be sent")
	}
	if _, has := doc["prompt_cache_breakpoint"]; has {
		t.Fatal("top-level cache marker not removed")
	}
	input := doc["input"].([]any)[0].(map[string]any)
	if _, has := input["prompt_cache_breakpoint"]; has {
		t.Fatal("item marker not removed")
	}
	part := input["content"].([]any)[0].(map[string]any)
	if _, has := part["prompt_cache_breakpoint"]; has {
		t.Fatal("part marker not removed")
	}
	tools := doc["tools"].([]any)
	if len(tools) != 1 || doc["tool_choice"] != "none" {
		t.Fatalf("tools/choice changed: %s", out)
	}
	props := tools[0].(map[string]any)["parameters"].(map[string]any)["properties"].(map[string]any)
	if props["prompt_cache_breakpoint"] == nil {
		t.Fatal("caller schema was modified")
	}
}

func TestCodexKeepsHostedToolLimitAndUnknownTools(t *testing.T) {
	out, err := applyCodexResponsesContract([]byte(`{"input":"hi","max_tool_calls":1,"tools":[{"type":"web_search"},{"name":"legacy"},{"type":"future"}]}`), "gpt-6.3-astra", true, OperationResponses, domain.ServiceTier(""))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["max_tool_calls"] != float64(1) || len(doc["tools"].([]any)) != 3 {
		t.Fatalf("hosted limit or declarations altered: %s", out)
	}
}

func TestClaude56OAuthPreservesSignedAdaptiveHistoryAndOmitsNull(t *testing.T) {
	body := []byte(`{"model":"alias","temperature":null,"top_k":null,"top_p":0,"messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"kept","signature":"synthetic-signed-marker"},{"type":"thinking","thinking":"unsigned"},{"type":"text","text":"answer"}]}]}`)
	out, err := applyClaudeMessagesContract(body, "claude-sonnet-5-6", true)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	if _, has := doc["temperature"]; has {
		t.Fatal("temperature null leaked")
	}
	if _, has := doc["top_k"]; has {
		t.Fatal("top_k null leaked")
	}
	if doc["top_p"] != float64(0) {
		t.Fatal("explicit top_p unexpectedly removed")
	}
	content := doc["messages"].([]any)[0].(map[string]any)["content"].([]any)
	if len(content) != 2 || content[0].(map[string]any)["signature"] != "synthetic-signed-marker" || content[1].(map[string]any)["text"] != "answer" {
		t.Fatalf("unexpected history: %s", out)
	}
}
