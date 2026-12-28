package serving

import (
	"context"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/formats"
)

func TestNoOutputFailover(t *testing.T) {
	for _, tc := range []struct {
		protocol     domain.UpstreamProtocol
		pre, success string
	}{
		{domain.ProtocolOpenAIChat, ": ping\n\ndata: " + `{"id":"old","choices":[{"delta":{"role":"assistant","content":""}}]}` + "\n\n", `data: {"choices":[{"delta":{"content":"answer"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"},
		{domain.ProtocolAnthropicMessages, `event: ping
data: {"type":"ping"}

event: message_start
data: {"type":"message_start","message":{"id":"old","usage":{"input_tokens":77}}}

`, `data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"answer"}}

data: {"type":"message_stop"}

`},
	} {
		for _, client := range []domain.UpstreamProtocol{tc.protocol, domain.ProtocolOpenAIResponses} {
			t.Run(string(tc.protocol)+"/"+string(client), func(t *testing.T) {
				first, second := runtimeCandidate("one"), runtimeCandidate("two")
				first.Protocol, second.Protocol = tc.protocol, tc.protocol
				second.GroupRank = 1
				transport := &sequenceTransport{responses: []*UpstreamResponse{sseResp(tc.pre), sseResp(tc.success)}}
				w := httptest.NewRecorder()
				req := executeTestRequest(w, []*domain.RouteCandidate{first, second})
				req.ClientProtocol = client
				if client == domain.ProtocolOpenAIResponses {
					req.Envelope.ClientBody = []byte(`{"model":"public-model","input":"hi","stream":true}`)
				}
				req.IsStream = true
				step := &ExecuteStep{Bridge: testProtocolBridge{}, Transport: transport, Budget: RetryBudget{MaxAttempts: 2}}
				err := step.Execute(context.Background(), req)
				if err != nil || transport.calls != 2 || req.RequestStatus != domain.RequestSuccess || strings.Contains(w.Body.String(), "old") || !strings.Contains(w.Body.String(), "answer") || req.TokenUsage.PromptTokens == 77 {
					t.Fatalf("calls=%d err=%v status=%s tokens=%+v output=%s", transport.calls, err, req.RequestStatus, req.TokenUsage, w.Body.String())
				}
				if req.Attempts[0].FirstOutputMs != 0 || req.Attempts[0].FirstByteMs != 0 {
					t.Fatal("preamble committed or counted as content")
				}
			})
		}
	}
}

func TestStreamQuotaAccounting(t *testing.T) {
	for _, tc := range []struct {
		name, data        string
		afterOutput, sync bool
	}{
		{"nested", `{"type":"response.failed","response":{"status":"failed","error":{"code":"usage_limit_reached","resets_in_seconds":3600}}}`, false, false},
		{"type", `{"type":"error","error":{"type":"usage_limit_reached"}}`, false, false},
		{"delivered", `{"type":"error","error":{"code":"usage_limit_reached"}}`, true, false},
		{"sync bridge", `{"type":"response.failed","response":{"error":{"code":"usage_limit_reached"}}}`, false, true},
		{"paired", `{"type":"error","error":{"type":"usage_limit_reached","resets_in_seconds":3600}}` + "\n\ndata: " + `{"type":"response.failed","response":{"status":"failed","error":{"code":"rate_limit_exceeded"},"usage":{"input_tokens":12,"output_tokens":0}}}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			av, server := servingAvailability(t)
			now := time.Now()
			server.SetTime(now)
			first, second := runtimeCandidate("one"), runtimeCandidate("two")
			first.Protocol, second.Protocol = domain.ProtocolOpenAIResponses, domain.ProtocolOpenAIResponses
			second.GroupRank = 1
			body := "data: " + tc.data + "\n\n"
			if tc.afterOutput {
				body = `data: {"type":"response.output_text.delta","delta":"answer"}` + "\n\n" + body
			}
			success := `data: {"type":"response.completed","response":{"id":"resp_ok","status":"completed","output":[],"usage":{"input_tokens":2,"output_tokens":1}}}` + "\n\n"
			transport := &sequenceTransport{responses: []*UpstreamResponse{sseResp(body), sseResp(success)}}
			for _, response := range transport.responses {
				response.Headers.Set("Content-Type", "text/event-stream")
			}
			w := httptest.NewRecorder()
			req := executeTestRequest(w, []*domain.RouteCandidate{first, second})
			req.ClientProtocol = domain.ProtocolOpenAIResponses
			req.IsStream = !tc.sync
			req.Envelope.ClientBody = []byte(fmt.Sprintf(`{"model":"public-model","input":"hi","stream":%t}`, req.IsStream))
			step := &ExecuteStep{Bridge: testProtocolBridge{}, Transport: transport, Availability: av, Budget: RetryBudget{MaxAttempts: 2}}
			err := step.Execute(context.Background(), req)
			if err != nil || len(req.Attempts) < 1 {
				t.Fatalf("calls=%d err=%v", transport.calls, err)
			}
			a := req.Attempts[0]
			if a.Outcome != ResultQuotaExhausted || a.UpstreamErrorCode != "usage_limit_reached" || !a.CooldownEntered || a.RetryAt <= now.UnixMilli() || a.FailureScope != scopeOfKind(candidateScopes(first, nil), "rate_limit") {
				t.Fatalf("outcome=%v code=%s cool=%t retry=%d", a.Outcome, a.UpstreamErrorCode, a.CooldownEntered, a.RetryAt)
			}
			if strings.Contains(tc.data, "resets_in_seconds") && a.RetryAt < now.Add(59*time.Minute).UnixMilli() {
				t.Fatalf("reset lost: %d", a.RetryAt)
			}
			if tc.name == "paired" && a.UsageEvidence.Fields["input_tokens"] != 12 {
				t.Fatal("failed attempt usage lost")
			}
			if tc.afterOutput {
				if transport.calls != 1 || !ShouldVoidBilling(req) || !strings.Contains(w.Body.String(), "response.failed") {
					t.Fatalf("replayed or billed: %d %s", transport.calls, w.Body.String())
				}
			} else if transport.calls != 2 || req.Attempts[1].Outcome != ResultSuccess || req.TokenUsage.PromptTokens != 2 || strings.Contains(w.Body.String(), "usage_limit_reached") {
				t.Fatalf("failed recovery calls=%d body=%s", transport.calls, w.Body.String())
			}
		})
	}
}

func TestStreamQuotaOnlyUsesStructuredSignals(t *testing.T) {
	for _, tc := range []struct {
		payload string
		quota   bool
	}{
		{`{"type":"error","code":"usage_limit_reached"}`, true},
		{`{"type":"error","status":401,"error":{"code":"usage_limit_reached"}}`, false},
		{`{"type":"error","error":{"message":"usage_limit_reached"}}`, false},
		{`{"type":"error","error":{"code":"other_usage_limit_reached"}}`, false},
		{`{"choices":[{"delta":{"content":"usage_limit_reached"}}]}`, false},
	} {
		req := newStreamReq()
		req.Candidate.Protocol = domain.ProtocolOpenAIResponses
		raw := []byte(tc.payload)
		observeStreamQuota(req, formats.InspectStreamOutcome(raw, ""), raw, nil)
		if (req.streamQuota != nil) != tc.quota {
			t.Fatalf("unexpected classification %s", tc.payload)
		}
	}
}

func TestPoolStreamQuotaChangesCredentialBeforeOutput(t *testing.T) {
	av, _ := servingAvailability(t)
	pool := &expandedTestPool{&recordingOAuthPool{}}
	first := sseResp("")
	reader, writer := io.Pipe()
	defer writer.Close()
	first.Body = reader
	go func() { _, _ = io.WriteString(writer, "data: "+`{"error":{"type":"usage_limit_reached"}}`+"\n\n") }()
	good := sseResp("data: " + `{"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n")
	transport := &sequenceTransport{responses: []*UpstreamResponse{first, good}}
	req := executeTestRequest(httptest.NewRecorder(), []*domain.RouteCandidate{poolCandidate()})
	req.IsStream = true
	step := &ExecuteStep{Bridge: testProtocolBridge{}, Availability: av, Transport: transport, OAuthPool: pool, Budget: RetryBudget{MaxAttempts: 2}}
	done := make(chan error, 1)
	go func() { done <- step.Execute(context.Background(), req) }()
	select {
	case err := <-done:
		if err != nil || len(req.Attempts) != 2 || req.Attempts[0].Outcome != ResultQuotaExhausted || req.Attempts[0].CredentialID == req.Attempts[1].CredentialID || req.Attempts[1].Outcome != ResultSuccess {
			t.Fatalf("err=%v attempts=%+v", err, req.Attempts)
		}
	case <-time.After(2 * time.Second):
		writer.Close()
		<-done
		t.Fatal("did not leave the failed stream before EOF")
	}
}

// The provider sends an error without terminating its HTTP response.
type quotaHoldTransport struct {
	sequenceTransport
	writer *io.PipeWriter
}

func (tr *quotaHoldTransport) Do(ctx context.Context, req *UpstreamRequest) (*UpstreamResponse, error) {
	if tr.calls == 0 {
		context.AfterFunc(ctx, func() { _ = tr.writer.CloseWithError(ctx.Err()) })
	}
	return tr.sequenceTransport.Do(ctx, req)
}

func TestStreamQuotaDoesNotWaitForProviderDisconnect(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stream bool
	}{{"stream", true}, {"sync", false}} {
		t.Run(tc.name, func(t *testing.T) {
			first, second := runtimeCandidate("one"), runtimeCandidate("two")
			first.Protocol, second.Protocol = domain.ProtocolOpenAIResponses, domain.ProtocolOpenAIResponses
			second.GroupRank = 1
			reader, writer := io.Pipe()
			defer writer.Close()
			failure := sseResp("")
			failure.Body = reader
			go func() {
				_, _ = io.WriteString(writer, "data: "+`{"type":"error","code":"usage_limit_reached"}`+"\n\n")
			}()
			good := sseResp("data: " + `{"type":"response.completed","response":{"id":"resp_ok","status":"completed","output":[],"usage":{"input_tokens":2,"output_tokens":1}}}` + "\n\n")
			tr := &quotaHoldTransport{writer: writer}
			tr.responses = []*UpstreamResponse{failure, good}
			for _, r := range tr.responses {
				r.Headers.Set("Content-Type", "text/event-stream")
			}
			req := executeTestRequest(httptest.NewRecorder(), []*domain.RouteCandidate{first, second})
			req.ClientProtocol, req.IsStream = domain.ProtocolOpenAIResponses, tc.stream
			req.Envelope.ClientBody = []byte(fmt.Sprintf(`{"model":"public-model","input":"hi","stream":%t}`, tc.stream))
			step := &ExecuteStep{Bridge: testProtocolBridge{}, Transport: tr, Budget: RetryBudget{MaxAttempts: 2}}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if err := step.Execute(ctx, req); err != nil || tr.calls != 2 || req.RequestStatus != domain.RequestSuccess || req.Attempts[0].Outcome != ResultQuotaExhausted {
				t.Fatalf("calls=%d err=%v status=%s", tr.calls, err, req.RequestStatus)
			}
		})
	}
}

func TestToolAndRefusalOutputForbidReplay(t *testing.T) {
	for _, tc := range []struct {
		protocol domain.UpstreamProtocol
		event    string
	}{
		{domain.ProtocolOpenAIChat, `{"choices":[{"delta":{"tool_calls":[{"function":{"name":"read"}}]}}]}`},
		{domain.ProtocolOpenAIChat, `{"choices":[{"delta":{"refusal":"cannot do that"}}]}`},
		{domain.ProtocolAnthropicMessages, `{"type":"content_block_start","content_block":{"type":"tool_use","name":"read","input":{}}}`},
		{domain.ProtocolOpenAIResponses, `{"type":"response.output_item.added","item":{"type":"function_call","name":"read"}}`},
	} {
		first, second := runtimeCandidate("one"), runtimeCandidate("two")
		first.Protocol, second.Protocol = tc.protocol, tc.protocol
		tr := &sequenceTransport{responses: []*UpstreamResponse{sseResp("data: " + tc.event + "\n\n"), sseResp("")}}
		w := httptest.NewRecorder()
		req := executeTestRequest(w, []*domain.RouteCandidate{first, second})
		req.ClientProtocol = tc.protocol
		req.IsStream = true
		step := &ExecuteStep{Bridge: testProtocolBridge{}, Transport: tr, Budget: RetryBudget{MaxAttempts: 2}}
		_ = step.Execute(context.Background(), req)
		if tr.calls != 1 || !req.ResponseCommitted || !strings.Contains(w.Body.String(), "error") || !ShouldVoidBilling(req) {
			t.Fatalf("%s: calls=%d body=%s", tc.protocol, tr.calls, w.Body.String())
		}
	}
}
