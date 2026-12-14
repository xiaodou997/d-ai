package formats

import (
	"encoding/json"
	"testing"
	"time"
)

func TestResponsesCreationTimeCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  FormatID
		body string
		want uint64
	}{
		{"Claude conversion", FormatClaudeMessages, `{"id":"msg-1","model":"claude","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`, 0},
		{"preserve Responses time", FormatOpenAIResponses, `{"id":"resp-1","model":"gpt","status":"completed","created_at":1700000000,"output":[]}`, 1700000000},
		{"repair null time", FormatOpenAIResponses, `{"id":"resp-1","model":"gpt","status":"completed","created_at":null,"output":[]}`, 0},
		{"preserve Chat time", FormatOpenAIChat, `{"id":"chatcmpl-1","model":"gpt","created":1700000001,"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`, 1700000001},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := uint64(time.Now().Unix())
			body, err := ConvertResponse(tc.src, FormatOpenAIResponses, []byte(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			obj, _ := decodeObject(body)
			created, ok := asUint(field(obj, "created_at"))
			if !ok || created == 0 {
				t.Fatal("Responses object has no numeric creation time")
			}
			if tc.want != 0 && created != tc.want {
				t.Fatalf("creation time = %d, want %d", created, tc.want)
			}
			if tc.want == 0 && (created < before || created > uint64(time.Now().Unix())) {
				t.Fatal("fallback timestamp is outside response generation time")
			}
		})
	}
}

func TestResponsesStreamUsesOneCreationTime(t *testing.T) {
	provider, _ := NewStreamProvider(FormatClaudeMessages, "claude")
	emitter, _ := NewStreamEmitter(FormatOpenAIResponses)
	output := pumpStream(t, provider, emitter, []string{
		`data: {"type":"message_start","message":{"id":"msg-1","model":"claude","usage":{"input_tokens":1,"output_tokens":0}}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`,
		`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
		`data: {"type":"message_stop"}`,
	})
	events, _ := collectSSE(t, output)
	var timestamp uint64
	count := 0
	for _, event := range events {
		response, ok := decodeObject(field(event, "response"))
		if !ok {
			continue
		}
		created, ok := asUint(field(response, "created_at"))
		if !ok || created == 0 {
			t.Fatal("streamed Responses object missing creation time")
		}
		if timestamp != 0 && timestamp != created {
			t.Fatal("creation time changed within one stream")
		}
		timestamp = created
		count++
	}
	if count != 3 {
		t.Fatalf("checked %d response objects, want created, in_progress, completed", count)
	}
}

func TestResponsesReasoningUsesMappedModel(t *testing.T) {
	const chat = `{"model":"public-alias","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"max"}`
	const direct = `{"model":"gpt-6.3-astra","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"max"}`
	const astra = "gpt-6.3-astra"
	for _, tc := range []struct {
		name               string
		src                FormatID
		body, target, want string
	}{
		{"alias to Astra", FormatOpenAIChat, chat, astra, "max"},
		{"direct Astra", FormatOpenAIChat, direct, "", "max"},
		{"legacy model", FormatOpenAIChat, chat, "gpt-5.5", "xhigh"},
		{"custom model", FormatOpenAIChat, chat, "gpt-6.3-astra-custom", "xhigh"},
		{"Astra alias to legacy", FormatOpenAIChat, direct, "gpt-5.5", "xhigh"},
		{"do not promote xhigh", FormatOpenAIChat, `{"model":"gpt-6.3-astra","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"xhigh"}`, "", "xhigh"},
		{"explicit Claude effort", FormatClaudeMessages, `{"model":"alias","messages":[{"role":"user","content":"hi"}],"output_config":{"effort":"max"}}`, astra, "max"},
		{"do not promote Claude budget", FormatClaudeMessages, `{"model":"alias","messages":[{"role":"user","content":"hi"}],"thinking":{"type":"enabled","budget_tokens":8192}}`, astra, "xhigh"},
		{"native Responses untouched", FormatOpenAIResponses, `{"model":"custom","input":"hi","reasoning":{"effort":"max"}}`, "", "max"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := ConvertRequest(tc.src, FormatOpenAIResponses, []byte(tc.body), tc.target, true)
			if err != nil {
				t.Fatal(err)
			}
			root, _ := decodeObject(out)
			reasoning, _ := decodeObject(field(root, "reasoning"))
			if got := getStr(reasoning, "effort"); got != tc.want {
				t.Fatalf("reasoning.effort = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGeminiThinkingUsesMappedModelProtocol(t *testing.T) {
	for _, tc := range []struct {
		name, model, effort, level string
		budget                     uint64
	}{
		{"Gemini 4", "gemini-4-argon", "medium", "medium", 0},
		{"Gemini 3", "gemini-3-flash", "high", "high", 0},
		{"resource model", "projects/test/locations/global/publishers/google/models/gemini-4-argon", "low", "low", 0},
		{"cap stronger effort", "gemini-4-argon", "xhigh", "high", 0},
		{"Gemini 2.5", "gemini-2.5-pro", "high", "", 4096},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input, _ := json.Marshal(map[string]any{"model": "public-alias", "messages": []any{map[string]any{"role": "user", "content": "hi"}}, "reasoning_effort": tc.effort})
			output, err := ConvertRequest(FormatOpenAIChat, FormatGeminiGenerate, input, tc.model, true)
			if err != nil {
				t.Fatal(err)
			}
			root, _ := decodeObject(output)
			gc, _ := decodeObject(field(root, "generationConfig"))
			thinking, _ := decodeObject(field(gc, "thinkingConfig"))
			if tc.level != "" {
				if getStr(thinking, "thinkingLevel") != tc.level {
					t.Fatalf("unexpected thinking config: %s", field(gc, "thinkingConfig"))
				}
				if field(thinking, "thinkingBudget") != nil {
					t.Fatal("level and budget must not be sent together")
				}
			} else if budget, _ := asUint(field(thinking, "thinkingBudget")); budget != tc.budget {
				t.Fatalf("legacy budget = %d, want %d", budget, tc.budget)
			}
		})
	}
}

func TestGeminiThinkingLevelSurvivesCrossProtocolConversion(t *testing.T) {
	for _, src := range []string{
		`{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"thinkingConfig":{"thinkingLevel":"HIGH","includeThoughts":true}}}`,
		`{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generation_config":{"thinking_config":{"thinking_level":"high","include_thoughts":true}}}`,
		`{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"thinkingConfig":{"thinkingLevel":"high","includeThoughts":false}}}`,
	} {
		for _, dst := range []FormatID{FormatOpenAIChat, FormatOpenAIResponses, FormatClaudeMessages} {
			output, err := ConvertRequest(FormatGeminiGenerate, dst, []byte(src), "mapped", true)
			if err != nil {
				t.Fatal(err)
			}
			if effort := ExtractReasoningEffort(dst, output); effort != "high" {
				t.Fatalf("%s lost Gemini level: %s", dst, output)
			}
		}
		if effort := ExtractReasoningEffort(FormatGeminiGenerate, []byte(src)); effort != "high" {
			t.Fatal("usage metadata lost Gemini level")
		}
	}
}

func TestChatToResponsesFinishStatus(t *testing.T) {
	for _, tc := range []struct {
		finish, status, reason string
	}{
		{"length", "incomplete", "max_output_tokens"},
		{"content_filter", "incomplete", "content_filter"},
		{"stop", "completed", ""},
	} {
		t.Run(tc.finish, func(t *testing.T) {
			check := func(raw json.RawMessage) {
				t.Helper()
				var response struct {
					Status  string
					Details *struct{ Reason string } `json:"incomplete_details"`
					Output  []struct {
						Status  string
						Content []struct{ Text string }
					}
					Usage struct {
						Total int `json:"total_tokens"`
					}
				}
				if err := json.Unmarshal(raw, &response); err != nil {
					t.Fatal(err)
				}
				if response.Status != tc.status || response.Usage.Total != 7 || len(response.Output) != 1 || response.Output[0].Status != tc.status || len(response.Output[0].Content) != 1 || response.Output[0].Content[0].Text != "hello" {
					t.Fatalf("unexpected response: %s", raw)
				}
				if tc.reason == "" && response.Details != nil || tc.reason != "" && (response.Details == nil || response.Details.Reason != tc.reason) {
					t.Fatalf("unexpected incomplete_details: %s", raw)
				}
			}
			const usage = `{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}`
			body, err := ConvertResponse(FormatOpenAIChat, FormatOpenAIResponses, []byte(
				`{"choices":[{"message":{"role":"assistant","content":"hello"},"finish_reason":"`+tc.finish+`"}],"usage":`+usage+`}`))
			if err != nil {
				t.Fatal(err)
			}
			check(body)

			provider, _ := NewStreamProvider(FormatOpenAIChat, "example")
			emitter, _ := NewStreamEmitter(FormatOpenAIResponses)
			stream := pumpStream(t, provider, emitter, []string{
				`data: {"choices":[{"delta":{"content":"hello"},"finish_reason":null}]}`,
				`data: {"choices":[{"delta":{},"finish_reason":"` + tc.finish + `"}]}`,
				`data: {"choices":[],"usage":` + usage + `}`,
				`data: [DONE]`,
			})
			events, _ := collectSSE(t, stream)
			var terminals int
			for _, event := range events {
				switch typ := getStr(event, "type"); typ {
				case "response.completed", "response.incomplete":
					terminals++
					if typ != "response."+tc.status {
						t.Fatalf("unexpected terminal event %q", typ)
					}
					check(field(event, "response"))
				case "response.output_item.done":
					item, _ := decodeObject(field(event, "item"))
					if got := getStr(item, "status"); got != tc.status {
						t.Fatalf("output item status = %q", got)
					}
				}
			}
			if terminals != 1 {
				t.Fatalf("got %d terminal events", terminals)
			}
		})
	}
}
