package bridgefmt

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	miniredis "github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"

	"xiaodou/dai/internal/ai/adapters/clienttransport"
	redisadapter "xiaodou/dai/internal/ai/adapters/redis"
	"xiaodou/dai/internal/ai/clientruntime"
	"xiaodou/dai/internal/ai/core/identity"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/serving"
)

type compactionPool struct{ nativePool }

func (p *compactionPool) SelectPinnedCredential(ctx context.Context, poolID, id string) (*domain.OAuthCredential, error) {
	if id != "c1" {
		return nil, fmt.Errorf("unexpected compaction credential %q", id)
	}
	fixed := nativePool{provider: p.provider}
	return fixed.SelectCredentialFromPool(ctx, poolID, "")
}

func codexCompactionCall(t *testing.T, upstream *httptest.Server) func(string, []byte, bool, int, int) []byte {
	t.Helper()
	transport := nativeHTTP{target: upstream.URL, client: upstream.Client()}
	runtime := clientruntime.New(clienttransport.New(transport), nil)
	t.Cleanup(func() { runtime.Stop(context.Background()) })
	server := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	step := &serving.ExecuteStep{
		Transport: transport, ClientRuntime: runtime, Bridge: NewRuntime(),
		OAuthPool:       &compactionPool{nativePool{provider: domain.FixedProviderCodex}},
		ResponseAnchors: redisadapter.NewRedisSticky(client), Budget: serving.RetryBudget{MaxAttempts: 1},
	}
	return func(path string, body []byte, stream bool, wantIn, wantOut int) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		req := chainRequest(t.Context(), w, domain.FixedProviderCodex, domain.ProtocolOpenAIResponses, stream, false)
		req.Subject = &identity.Subject{TenantID: "tenant", APIKeyID: "key"}
		req.ClientPath = path
		req.Envelope.R.URL.Path = path
		req.Envelope.ClientBody = body
		if err := step.Execute(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		if w.Code != 200 || req.UsageEvidence.Tokens().PromptTokens != wantIn || req.UsageEvidence.Tokens().CompletionTokens != wantOut {
			t.Fatalf("status=%d usage=%+v response=%s", w.Code, req.UsageEvidence, w.Body)
		}
		return w.Body.Bytes()
	}
}

func TestCodexCompactWindowCanContinueAndMetersBothCalls(t *testing.T) {
	const sealed = "opaque-example-envelope"
	var calls []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Stream bool
			Input  []struct {
				Type      string
				Encrypted string      `json:"encrypted_content"`
				Marker    json.Number `json:"marker"`
			}
			Previous string `json:"previous_response_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		calls = append(calls, r.URL.Path)
		switch r.URL.Path {
		case "/backend-api/codex/responses/compact":
			if body.Stream || body.Previous != "resp_1" || r.Header.Get("Accept") != "application/json" ||
				r.Header.Get("Authorization") != "Bearer access-1" {
				t.Errorf("unexpected compact request: %+v", body)
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"object":"response.compaction","id":"cmp-1","model":"native-model","output":[{"type":"compaction","encrypted_content":"`+sealed+`","marker":9007199254740993}],"usage":{"input_tokens":8,"output_tokens":2}}`)
		case "/backend-api/codex/responses":
			if !body.Stream || len(body.Input) != 1 || (len(calls) > 1 && (body.Input[0].Encrypted != sealed || body.Input[0].Marker != "9007199254740993")) {
				t.Errorf("lost compacted input: %+v", body)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, nativeToolStream(domain.FixedProviderCodex))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	call := codexCompactionCall(t, up)
	call("/v1/responses", []byte(`{"model":"public","input":"hello"}`), false, 7, 3)
	raw := call(domain.ResponsesCompactPath, []byte(`{"model":"public","previous_response_id":"resp_1"}`), false, 8, 2)
	var compact struct{ Output json.RawMessage }
	if err := json.Unmarshal(raw, &compact); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(compact.Output, []byte(sealed)) {
		t.Fatalf("invalid window: %s", raw)
	}
	call("/v1/responses", []byte(`{"model":"public","input":`+string(compact.Output)+`}`), false, 7, 3)
	if len(calls) != 3 {
		t.Fatalf("upstream calls %v", calls)
	}
}

func TestCodexRemoteCompactionV2StreamAndContinue(t *testing.T) {
	const item = `{"type":"compaction","id":"cmp-1","encrypted_content":"opaque-native-model","marker":9007199254740993}`
	var calls int
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body struct {
			Stream bool
			Input  []json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if !body.Stream || r.URL.Path != "/backend-api/codex/responses" || len(body.Input) != 2 {
			t.Errorf("unexpected V2 request on %s: %+v", r.URL.Path, body)
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if calls == 1 {
			if string(body.Input[1]) != `{"type":"compaction_trigger"}` {
				t.Errorf("missing compaction trigger: %s", body.Input[1])
			}
			io.WriteString(w, "data: "+`{"type":"response.output_item.done","output_index":0,"item":`+item+`}`+"\n\n")
			io.WriteString(w, "data: "+`{"type":"response.completed","response":{"id":"resp-cmp","model":"native-model","status":"completed","output":[`+item+`],"usage":{"input_tokens":41,"output_tokens":4}}}`+"\n\n")
			return
		}
		var got struct {
			Type, ID  string
			Encrypted string `json:"encrypted_content"`
			Marker    json.Number
		}
		if err := json.Unmarshal(body.Input[0], &got); err != nil || got.Type != "compaction" || got.ID != "cmp-1" || got.Encrypted != "opaque-native-model" || got.Marker != "9007199254740993" {
			t.Errorf("compaction item changed on replay: %s", body.Input[0])
		}
		io.WriteString(w, nativeToolStream(domain.FixedProviderCodex))
	}))
	defer up.Close()
	call := codexCompactionCall(t, up)
	stream := call("/v1/responses", []byte(`{"model":"public","stream":true,"input":[{"role":"user","content":"hello"},{"type":"compaction_trigger"}]}`), true, 41, 4)
	var replay json.RawMessage
	var responseID string
	for line := range bytes.SplitSeq(stream, []byte("\n")) {
		payload, ok := bytes.CutPrefix(line, []byte("data: "))
		if !ok || bytes.Equal(payload, []byte("[DONE]")) {
			continue
		}
		var frame struct {
			Type     string
			Item     json.RawMessage
			Response struct{ ID string }
		}
		if err := json.Unmarshal(payload, &frame); err != nil {
			t.Fatal(err)
		}
		switch frame.Type {
		case "response.output_item.done":
			replay = frame.Item
		case "response.completed":
			responseID = frame.Response.ID
		}
	}
	if len(replay) == 0 || responseID != "resp-cmp" {
		t.Fatalf("incomplete V2 stream: %s", stream)
	}
	call("/v1/responses", []byte(`{"model":"public","stream":true,"input":[`+string(replay)+`,{"role":"user","content":"continue"}]}`), true, 7, 3)
	if calls != 2 {
		t.Fatalf("upstream calls = %d", calls)
	}
}
