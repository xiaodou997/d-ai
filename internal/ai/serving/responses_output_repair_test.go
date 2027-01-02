package serving

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/formats"
)

const (
	repairMessage = `{"type":"message","id":"m","role":"assistant","content":[{"type":"output_text","text":"答复"}],"status":"completed"}`
	repairCall    = `{"type":"function_call","id":"f","call_id":"c","name":"fn","arguments":"{}","extension":9007199254740993}`
	repairReason  = `{"type":"reasoning","id":"r","summary":[],"encrypted_content":"opaque=="}`
	repairFinal   = `{"type":"response.completed", "sequence_number":27, "response":{"metadata":{"output":[],"n":9007199254740993},"id":"resp","status":"completed","usage":{"input_tokens":7,"output_tokens":3},"output":[ ]}}`
)

func itemDone(index int, item string) string {
	return fmt.Sprintf(`{"type":"response.output_item.done","response_id":"resp","output_index":%d,"item":%s}`, index, item)
}

func tryRepair(r *responsesOutputRepair, data, label string) []byte {
	ev := upstreamSSEEvent{data: []byte(data), event: label}
	outcome := formats.InspectStreamOutcome(ev.data, ev.event)
	return r.patch(ev, outcome, outcome.State)
}

func TestResponsesOutputRepairPassthrough(t *testing.T) {
	// No deltas are required. Index order differs from wire order, an exact
	// duplicate must not repeat the call, and an event-only type is allowed.
	frames := ": keepalive\r\n\r\n" + "data: " + itemDone(2, repairCall) + "\n\n" +
		"event: response.output_item.done\r\nid: 9\r\ndata: " + `{"output_index":0,` + "\r\ndata: " + `"item":` + repairReason + "}\r\n\r\n" +
		"data: " + itemDone(1, repairMessage) + "\n\n" + "data: " + itemDone(2, repairCall) + "\n\n"
	for _, test := range []struct {
		name, original, want string
	}{
		{"backfill", repairFinal, strings.Replace(repairFinal, "[ ]", "[ "+strings.Join([]string{repairReason, repairMessage, repairCall}, ",")+"]", 1)},
		{"authoritative", strings.Replace(repairFinal, "[ ]", "["+repairMessage+"]", 1), strings.Replace(repairFinal, "[ ]", "["+repairMessage+"]", 1)},
	} {
		for _, stream := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/stream=%v", test.name, stream), func(t *testing.T) {
				wire := frames + "id: terminal\nevent: response.completed\ndata: " + test.original + "\n\n"
				w := httptest.NewRecorder()
				cand := runtimeCandidate("one")
				cand.Protocol = domain.ProtocolOpenAIResponses
				req := executeTestRequest(w, []*domain.RouteCandidate{cand})
				req.ClientPath, req.ClientProtocol, req.IsStream = "/v1/responses", domain.ProtocolOpenAIResponses, stream
				req.Envelope.ClientBody = []byte(fmt.Sprintf(`{"model":"public-model","input":"hi","stream":%v}`, stream))
				resp := sseResp(wire)
				resp.Headers.Set("Content-Type", "text/event-stream")
				transport := &sequenceTransport{responses: []*UpstreamResponse{resp}}
				step := &ExecuteStep{Transport: transport, Bridge: testProtocolBridge{}}
				if err := step.Execute(t.Context(), req); err != nil {
					t.Fatal(err)
				}
				if stream {
					want := frames + "id: terminal\nevent: response.completed\ndata: " + test.want + "\n\n"
					if w.Body.String() != want {
						t.Fatalf("wrong forwarded SSE:\n%s\nwant:\n%s", w.Body.String(), want)
					}
				} else {
					var event struct{ Response json.RawMessage }
					if err := json.Unmarshal([]byte(test.want), &event); err != nil {
						t.Fatal(err)
					}
					if !bytes.Equal(w.Body.Bytes(), event.Response) || w.Header().Get("Content-Type") != "application/json" {
						t.Fatalf("wrong sync response: %s", w.Body.String())
					}
				}
				if transport.calls != 1 || req.ProviderTerminalState != domain.ProviderTerminalCompleted || req.TokenUsage.PromptTokens != 7 || req.TokenUsage.CompletionTokens != 3 || req.responsesAnchorID != "resp" {
					t.Fatalf("calls=%d terminal=%s usage=%+v id=%s", transport.calls, req.ProviderTerminalState, req.TokenUsage, req.responsesAnchorID)
				}
			})
		}
	}
}

func TestResponsesOutputRepairAbstains(t *testing.T) {
	seed := itemDone(0, repairCall)
	for _, tc := range []struct {
		name, extra, final string
	}{
		{"sparse", itemDone(2, repairReason), repairFinal},
		{"unfinished added", `{"type":"response.output_item.added","output_index":1,"item":{"type":"message","id":"m","status":"in_progress"}}`, repairFinal},
		{"unfinished delta", `{"type":"response.output_text.delta","output_index":1,"item_id":"m","delta":"partial"}`, repairFinal},
		{"late delta after done", `{"type":"response.function_call_arguments.delta","output_index":0,"item_id":"f","delta":"x"}`, repairFinal},
		{"missing index", `{"type":"response.output_item.done","item":{"type":"message"}}`, repairFinal},
		{"negative index", itemDone(-1, repairMessage), repairFinal},
		{"huge index", itemDone(1000000000, repairMessage), repairFinal},
		{"duplicate index", itemDone(0, repairMessage), repairFinal},
		{"duplicate id", itemDone(1, repairCall), repairFinal},
		{"partial snapshot", itemDone(1, strings.Replace(repairMessage, "completed", "in_progress", 1)), repairFinal},
		{"nonobject", itemDone(1, "null"), repairFinal},
		{"missing item type", itemDone(1, `{"id":"m"}`), repairFinal},
		{"duplicate member", itemDone(1, `{"type":"message","type":"other"}`), repairFinal},
		{"wrong response", strings.Replace(itemDone(1, repairMessage), `"resp"`, `"other"`, 1), repairFinal},
		{"wrong terminal id", "", strings.Replace(repairFinal, `"resp"`, `"other"`, 1)},
		{"missing output", "", strings.Replace(repairFinal, `,"output":[ ]`, "", 1)},
		{"null output", "", strings.Replace(repairFinal, "[ ]", "null", 1)},
		{"wrong output", "", strings.Replace(repairFinal, "[ ]", `"[]"`, 1)},
		{"failed status", "", strings.Replace(repairFinal, `"status":"completed"`, `"status":"failed"`, 1)},
		{"contradictory status", "", strings.Replace(repairFinal, `"status":"completed"`, `"status":"in_progress"`, 1)},
		{"failed event", "", strings.Replace(repairFinal, "response.completed", "response.failed", 1)},
		{"incomplete", "", strings.ReplaceAll(repairFinal, "completed", "incomplete")},
		{"done", "", "[DONE]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &responsesOutputRepair{}
			tryRepair(r, seed, "")
			tryRepair(r, tc.extra, "")
			if got := tryRepair(r, tc.final, ""); got != nil {
				t.Fatalf("unexpected rewrite: %s", got)
			}
		})
	}
	t.Run("event and payload disagree", func(t *testing.T) {
		r := &responsesOutputRepair{}
		tryRepair(r, seed, "response.output_item.added")
		if got := tryRepair(r, repairFinal, ""); got != nil {
			t.Fatalf("unexpected rewrite: %s", got)
		}
	})
}

func TestResponsesOutputRepairLimits(t *testing.T) {
	r := &responsesOutputRepair{}
	for i := range maxRepairItems {
		tryRepair(r, itemDone(i, fmt.Sprintf(`{"type":"extension","id":"id_%d"}`, i)), "")
	}
	if got := tryRepair(r, repairFinal, ""); got == nil {
		t.Fatal("final valid index rejected")
	}
	tryRepair(r, itemDone(maxRepairItems, repairMessage), "")
	if !r.disabled || r.items != nil || r.ids != nil {
		t.Fatal("out-of-bounds index retained the snapshot")
	}

	item := `{"type":"extension","opaque":"` + strings.Repeat("x", maxRepairItemBytes/2) + `"}`
	r = &responsesOutputRepair{}
	tryRepair(r, itemDone(0, item), "")
	if r.size != len(item) || r.disabled {
		t.Fatal("first item was not retained")
	}
	tryRepair(r, itemDone(1, item), "")
	tryRepair(r, itemDone(0, repairCall), "")
	if !r.disabled || r.size != 0 || r.items != nil || tryRepair(r, repairFinal, "") != nil {
		t.Fatal("byte cap failed to discard the entire repair")
	}
}

func TestResponsesOutputRepairCannotReplayOrLeakAnAttempt(t *testing.T) {
	for _, tc := range []struct {
		name, terminal string
		commit         bool
	}{
		{"precommit failure", `{"type":"response.failed","response":{"status":"failed","error":{"message":"unavailable"}}}`, false},
		{"failure after output", `{"type":"response.failed","response":{"status":"failed","error":{"message":"unavailable"},"usage":{"input_tokens":8,"output_tokens":1}}}`, true},
		{"unterminated after output", "[DONE]", true},
		{"reasoning only after output", repairFinal, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frames := ""
			if tc.commit {
				frames += "data: " + `{"type":"response.reasoning_summary_text.delta","output_index":0,"item_id":"r","delta":"thinking"}` + "\n\n"
			}
			frames += "data: " + itemDone(0, repairReason) + "\n\ndata: " + tc.terminal + "\n\n"
			first, second := runtimeCandidate("first"), runtimeCandidate("second")
			first.Protocol, second.Protocol = domain.ProtocolOpenAIResponses, domain.ProtocolOpenAIResponses
			second.GroupRank = 1
			transport := &sequenceTransport{responses: []*UpstreamResponse{sseResp(frames), sseResp("data: " + repairFinal + "\n\n")}}
			w := httptest.NewRecorder()
			req := executeTestRequest(w, []*domain.RouteCandidate{first, second})
			req.ClientPath, req.ClientProtocol, req.IsStream = "/v1/responses", domain.ProtocolOpenAIResponses, true
			req.Envelope.ClientBody = []byte(`{"model":"public-model","input":"hi","stream":true}`)
			step := &ExecuteStep{Transport: transport, Bridge: testProtocolBridge{}, Budget: RetryBudget{MaxAttempts: 2}}
			if err := step.Execute(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			if tc.commit {
				if transport.calls != 1 || strings.Contains(w.Body.String(), "response.completed") || !strings.Contains(w.Body.String(), "response.failed") ||
					req.RequestStatus != domain.RequestFailed || !ShouldVoidBilling(req) {
					t.Fatalf("failure converted/replayed: calls=%d status=%s wire=%s", transport.calls, req.RequestStatus, w.Body.String())
				}
				if tc.name == "failure after output" && req.TokenUsage.PromptTokens != 8 {
					t.Fatalf("failure usage lost: %+v", req.TokenUsage)
				}
			} else if transport.calls != 2 || strings.Contains(w.Body.String(), "opaque") || !strings.Contains(w.Body.String(), repairFinal) {
				t.Fatalf("stale receipt in new attempt: calls=%d wire=%s", transport.calls, w.Body.String())
			}
		})
	}
}
