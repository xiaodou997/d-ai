package formats

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
)

func TestClaudeWebSearchToResponses(t *testing.T) {
	const old = `{"type":"web_search_20250305","name":"web_search"}`
	const recent = `{"type":"web_search_20260209","name":"web_search"}`
	const custom = `{"type":"custom","name":"web_search","input_schema":{"type":"object","properties":{"query":{"type":"string"}}}}`
	const other = `{"name":"lookup","input_schema":{"type":"object"}}`
	const forced = `{"type":"tool","name":"web_search"}`
	hosted := map[string]any{"type": "web_search"}
	function := map[string]any{"type": "function", "name": "web_search"}
	for _, tc := range []struct {
		name, tools, choice string
		wantTools           []string
		wantChoice          any
	}{
		{"original", old, forced, []string{"web_search"}, hosted},
		{"newer", recent, forced, []string{"web_search"}, hosted},
		{"client only", custom, forced, []string{"function"}, function},
		{"client alongside hosted", old + "," + custom, forced, []string{"function", "web_search"}, function},
		{"client alongside hosted reversed", custom + "," + old, forced, []string{"function", "web_search"}, function},
		{"repeated native", old + "," + recent + "," + old, forced, []string{"web_search"}, hosted},
		{"other function", other + "," + old, `{"type":"tool","name":"lookup"}`, []string{"function", "web_search"}, map[string]any{"type": "function", "name": "lookup"}},
		{"absent", old, "", []string{"web_search"}, nil},
		{"auto", old, `{"type":"auto"}`, []string{"web_search"}, "auto"},
		{"any", old, `{"type":"any"}`, []string{"web_search"}, "required"},
		{"none", old, `{"type":"none"}`, []string{"web_search"}, "none"},
		{"no declarations", "", forced, nil, function},
	} {
		t.Run(tc.name, func(t *testing.T) {
			choice := ""
			if tc.choice != "" {
				choice = `,"tool_choice":` + tc.choice
			}
			body := fmt.Sprintf(`{"model":"in","messages":[{"role":"user","content":"test"}],"tools":[%s]%s,"builtin_tools":[%s]}`, tc.tools, choice, old)
			out, err := ConvertRequest(FormatClaudeMessages, FormatOpenAIResponses, []byte(body), "up", false)
			if err != nil {
				t.Fatal(err)
			}
			var decoded struct {
				Tools  []map[string]any `json:"tools"`
				Choice any              `json:"tool_choice"`
			}
			if err := json.Unmarshal(out, &decoded); err != nil {
				t.Fatal(err)
			}
			var types []string
			for _, tool := range decoded.Tools {
				types = append(types, tool["type"].(string))
				if tool["type"] == "web_search" && !reflect.DeepEqual(tool, hosted) {
					t.Fatalf("invalid hosted declaration: %s", out)
				}
				if tool["type"] == "function" && tool["name"] == "web_search" {
					schema := map[string]any{"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string"}}}
					if !reflect.DeepEqual(tool["parameters"], schema) {
						t.Fatalf("client function schema lost: %s", out)
					}
				}
			}
			if !reflect.DeepEqual(types, tc.wantTools) || !reflect.DeepEqual(decoded.Choice, tc.wantChoice) {
				t.Fatalf("tools=%v choice=%v: %s", types, decoded.Choice, out)
			}
		})
	}
}

func TestClaudeWebSearchRejectsUnrepresentableRequests(t *testing.T) {
	for _, tool := range []string{
		`{"name":"web_search","type":"web_search_future"}`,
		`{"name":"alias","type":"web_search_20250305"}`,
		`{"name":"web_search","type":"web_search_20250305","max_uses":2}`,
		`{"name":"web_search","type":"web_search_20250305","allowed_domains":["example.org/docs"]}`,
		`{"name":"web_search","type":"web_search_20260209","blocked_domains":["example.org"]}`,
		`{"name":"web_search","type":"web_search_20260209","allowed_callers":["direct"]}`,
		`{"name":"web_search","type":"web_search_20250305"},{"name":"web_search","type":"web_search_20250305","max_uses":1}`,
	} {
		body := fmt.Sprintf(`{"messages":[{"role":"user","content":"sample"}],"tools":[%s]}`, tool)
		if out, err := ConvertRequest(FormatClaudeMessages, FormatOpenAIResponses, []byte(body), "fixture", true); err == nil || len(out) != 0 {
			t.Fatalf("silently weakened %s: %s", tool, out)
		}
	}
	for _, choice := range []string{`{"type":"other"}`, `{"type":"auto","disable_parallel_tool_use":"true"}`, `{"type":"auto","name":"web_search"}`, `{"name":"web_search"}`, `{"type":"tool","name":"web_search","limit":0}`} {
		body := fmt.Sprintf(`{"messages":[{"role":"user","content":"sample"}],"tools":[{"type":"web_search_20250305","name":"web_search"}],"tool_choice":%s}`, choice)
		if out, err := ConvertRequest(FormatClaudeMessages, FormatOpenAIResponses, []byte(body), "fixture", true); err == nil || len(out) != 0 {
			t.Fatalf("silently broadened tool_choice %s: %s", choice, out)
		}
	}
}
