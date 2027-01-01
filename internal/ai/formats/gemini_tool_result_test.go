package formats

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestGeminiToolFailureSurvivesConversion(t *testing.T) {
	for _, tc := range []struct {
		name        string
		failed      bool
		value, want string
	}{
		{"same success", false, `"exit 1"`, `"result":"exit 1"`},
		{"same failure", true, `"exit 1"`, `"error":"exit 1"`},
		{"structured failure", true, `{"code":987654321098765432}`, `"error":{"code":987654321098765432}`},
		{"empty failure", true, `null`, `"error":"Tool execution failed"`},
		{"business field", false, `{"error":"historical"}`, `"result":{"error":"historical"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := fmt.Sprintf(`{"model":"a","max_tokens":40,"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"c1","name":"lookup","input":{}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"c1","content":%s,"is_error":%t}]}]}`, tc.value, tc.failed)
			got, err := ConvertRequest(FormatClaudeMessages, FormatGeminiGenerate, []byte(src), "b", false)
			if err != nil || !strings.Contains(string(got), tc.want) || strings.Count(string(got), `"name":"lookup"`) != 2 {
				t.Fatalf("got %s err=%v", got, err)
			}
			back, err := ConvertRequest(FormatGeminiGenerate, FormatClaudeMessages, got, "a", false)
			if err != nil || !strings.Contains(string(back), fmt.Sprintf(`"is_error":%t`, tc.failed)) || !strings.Contains(string(back), `"tool_use_id":"c1"`) {
				t.Fatalf("back=%s err=%v", back, err)
			}
		})
	}
}

func TestGeminiToolFailureStream(t *testing.T) {
	for _, failed := range []bool{false, true} {
		key := "output"
		if failed {
			key = "error"
		}
		mess := fmt.Sprintf(`data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_result","tool_use_id":"c1","name":"lookup","content":"value","is_error":%t}}`, failed)
		got := string(pumpStream(t, newClaudeProvider("a"), newGeminiEmitter(), []string{mess}))
		if !strings.Contains(got, `"functionResponse"`) || !strings.Contains(got, `"id":"c1"`) || !strings.Contains(got, `"`+key+`":"value"`) {
			t.Fatalf("failed=%v output=%s", failed, got)
		}
		frame := fmt.Sprintf(`data: {"candidates":[{"content":{"parts":[{"functionResponse":{"id":"c1","name":"lookup","response":{"%s":"value"}}}]}}]}`, key)
		out := string(pumpStream(t, newGeminiProvider("a"), newClaudeEmitter(), []string{frame, frame}))
		if strings.Count(out, `"tool_use_id":"c1"`) != 1 || strings.Contains(out, `"is_error":true`) != failed || !strings.Contains(out, `"content":"value"`) {
			t.Fatalf("failed=%v output=%s", failed, out)
		}
	}
}

func TestGeminiToolErrorNullIsNotFailure(t *testing.T) {
	got, err := ConvertRequest(FormatGeminiGenerate, FormatClaudeMessages, json.RawMessage(`{"contents":[{"role":"user","parts":[{"functionResponse":{"id":"call","response":{"error":null,"result":"ok"}}}]}]}`), "test", false)
	if err != nil || !strings.Contains(string(got), `"is_error":false`) || !strings.Contains(string(got), `"content":"ok"`) {
		t.Fatalf("%s %v", got, err)
	}
}
