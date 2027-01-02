package bridgefmt

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"xiaodou/dai/internal/ai/adapters/clienttransport"
	"xiaodou/dai/internal/ai/clientruntime"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/serving"
)

type searchWireFixture struct {
	request *serving.UpstreamRequest
}

func (f *searchWireFixture) Do(_ context.Context, req *serving.UpstreamRequest) (*serving.UpstreamResponse, error) {
	f.request = req
	const completed = `{"id":"resp_sample","object":"response","status":"completed","model":"native-model","output":[{"type":"web_search_call","id":"ws_sample","status":"completed","action":{"type":"search","query":"sample"}},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"sample answer"}]}],"usage":{"input_tokens":7,"output_tokens":3}}`
	body, contentType := completed, "application/json"
	if req.Headers["Accept"] == "text/event-stream" {
		body = "data: " + `{"type":"response.output_text.delta","output_index":0,"content_index":0,"delta":"sample answer"}` + "\n\n" +
			"data: " + `{"type":"response.completed","response":` + completed + "}\n\n"
		contentType = "text/event-stream"
	}
	return &serving.UpstreamResponse{StatusCode: http.StatusOK, Headers: http.Header{"Content-Type": {contentType}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestClaudeHostedSearchWire(t *testing.T) {
	for _, codex := range []bool{false, true} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("codex=%t/stream=%t", codex, stream), func(t *testing.T) {
				ctx := context.Background()
				w := httptest.NewRecorder()
				req := chainRequest(ctx, w, domain.FixedProviderCodex, domain.ProtocolAnthropicMessages, stream, false)
				req.Envelope.ClientBody = []byte(fmt.Sprintf(`{"model":"public","max_tokens":128,"messages":[{"role":"user","content":"sample"}],"stream":%t,"tools":[{"type":"web_search_20250305","name":"web_search"}],"tool_choice":{"type":"tool","name":"web_search","disable_parallel_tool_use":true}}`, stream))
				wire := &searchWireFixture{}
				step := &serving.ExecuteStep{Transport: wire, Bridge: NewRuntime(), Budget: serving.RetryBudget{MaxAttempts: 1}}
				if codex {
					runtime := clientruntime.New(clienttransport.New(wire), nil)
					defer runtime.Stop(ctx)
					step.ClientRuntime = runtime
					step.OAuthPool = &nativePool{provider: domain.FixedProviderCodex}
				} else {
					cand := req.Candidates[0]
					cand.BaseURL, cand.APIKeyCiphertext = "https://example.invalid", "sample-key"
					cand.PoolID, cand.FixedProviderType = "", ""
				}
				if err := step.Execute(ctx, req); err != nil {
					t.Fatal(err)
				}
				if wire.request == nil || !strings.Contains(w.Body.String(), "sample answer") {
					t.Fatalf("no successful exchange: %s", w.Body.String())
				}
				if codex && wire.request.Headers["originator"] != "codex_cli_rs" || !codex && wire.request.URL != "https://example.invalid/v1/responses" {
					t.Fatalf("unexpected Responses route %s", wire.request.URL)
				}
				var out struct {
					Tools    []map[string]any `json:"tools"`
					Choice   map[string]any   `json:"tool_choice"`
					Stream   bool             `json:"stream"`
					Parallel *bool            `json:"parallel_tool_calls"`
				}
				if err := json.Unmarshal(wire.request.Body, &out); err != nil {
					t.Fatal(err)
				}
				if len(out.Tools) != 1 || len(out.Tools[0]) != 1 || out.Tools[0]["type"] != "web_search" || len(out.Choice) != 1 || out.Choice["type"] != "web_search" || out.Parallel == nil || *out.Parallel || out.Stream != (codex || stream) {
					t.Fatalf("wrong upstream wire: %s", wire.request.Body)
				}
			})
		}
	}
}

func TestClaudeSearchRestrictionsStillPassThroughToClaude(t *testing.T) {
	body := []byte(`{"model":"native-model","messages":[{"role":"user","content":"sample"}],"max_tokens":100,"tools":[{"type":"web_search_20250305","name":"web_search","max_uses":1,"allowed_domains":["example.org/path"]}],"tool_choice":{"type":"tool","name":"web_search"}}`)
	req := chainRequest(context.Background(), httptest.NewRecorder(), domain.FixedProviderClaudeOAuth, domain.ProtocolAnthropicMessages, false, false)
	req.Candidate = req.Candidates[0]
	plan, err := NewRuntime().PrepareRequest(req, body)
	if err != nil || string(plan.Body) != string(body) {
		t.Fatalf("Claude passthrough changed: %v %s", err, plan.Body)
	}
}
