package serving

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"xiaodou/dai/internal/ai/core/identity"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/routing"
)

type testResponseAnchors map[[3]string]routing.ResponseAnchor

func (a testResponseAnchors) GetResponseAnchor(_ context.Context, tenant, caller, id string) (*routing.ResponseAnchor, error) {
	if anchor, found := a[[3]string{tenant, caller, id}]; found {
		return &anchor, nil
	}
	return nil, nil
}

func (a testResponseAnchors) SetResponseAnchor(_ context.Context, tenant, caller, id string, anchor routing.ResponseAnchor) error {
	a[[3]string{tenant, caller, id}] = anchor
	return nil
}

func TestResponsesContinuationKeepsOriginalTarget(t *testing.T) {
	original := &domain.RouteCandidate{
		RouteID: "origin", EndpointID: "endpoint-1", ModelCode: "public-model", UpstreamModel: "provider-model",
		Protocol: domain.ProtocolOpenAIResponses, Timeouts: domain.DefaultRouteTimeouts(domain.CapabilityChat),
	}
	other := *original
	other.RouteID, other.EndpointID = "other", "endpoint-2"
	converted := *original
	converted.RouteID, converted.EndpointID, converted.Protocol = "bridge", "endpoint-3", domain.ProtocolOpenAIChat
	transport := &sequenceTransport{responses: []*UpstreamResponse{
		jsonResp(`{"id":"resp_first","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"Hello"}]}]}`),
		jsonResp(`{"id":"resp_second","status":"completed","output":[{"type":"function_call","name":"lookup"}]}`),
		{StatusCode: http.StatusBadRequest, Body: jsonResp(`{"error":{"code":"previous_response_not_found"}}`).Body},
	}}
	anchors := testResponseAnchors{}
	step := &ExecuteStep{Transport: transport, Bridge: testProtocolBridge{}, ResponseAnchors: anchors}

	run := func(key, body string, routes ...*domain.RouteCandidate) (*Request, error) {
		req := executeTestRequest(httptest.NewRecorder(), routes)
		req.Subject = &identity.Subject{TenantID: "tenant", APIKeyID: key}
		req.ClientProtocol = domain.ProtocolOpenAIResponses
		req.Envelope.ClientBody = []byte(body)
		return req, step.Execute(t.Context(), req)
	}
	if _, err := run("key-1", `{"input":"hello"}`, original); err != nil {
		t.Fatal(err)
	}
	continuation := `{"input":"continue","previous_response_id":"resp_first"}`
	for _, tc := range []struct {
		key    string
		routes []*domain.RouteCandidate
	}{
		{key: "key-2", routes: []*domain.RouteCandidate{original, &converted}},
		{key: "key-1", routes: []*domain.RouteCandidate{&other, &converted}},
	} {
		_, err := run(tc.key, continuation, tc.routes...)
		var api *APIError
		if !errors.As(err, &api) || api.Code != "previous_response_not_found" || transport.calls != 1 {
			t.Fatalf("unknown or inaccessible response: calls=%d err=%v", transport.calls, err)
		}
	}
	req, err := run("key-1", continuation, &other, &converted, original)
	if err != nil || req.Candidate.RouteID != original.RouteID || len(req.Attempts) != 1 || transport.calls != 2 ||
		!strings.Contains(string(transport.requests[1].Body), `"previous_response_id":"resp_first"`) {
		t.Fatalf("continuation target=%s attempts=%d calls=%d err=%v", req.Candidate.RouteID, len(req.Attempts), transport.calls, err)
	}
	_, err = run("key-1", continuation, &other, &converted, original)
	var api *APIError
	if !errors.As(err, &api) || api.Code != "previous_response_not_found" || transport.calls != 3 {
		t.Fatalf("expired upstream response: calls=%d err=%v", transport.calls, err)
	}
}

func TestResponsesContinuationPinsPoolCredential(t *testing.T) {
	route := poolCandidate()
	route.Protocol = domain.ProtocolOpenAIResponses
	pool := &pinnableOAuthPool{pinned: map[string]*domain.OAuthCredential{"origin": {ID: "origin"}}}
	transport := &sequenceTransport{responses: []*UpstreamResponse{
		jsonResp(`{"id":"resp_next","status":"completed","output":[{"type":"function_call","name":"lookup"}]}`),
	}}
	anchors := testResponseAnchors{{"tenant", "key", "resp_first"}: {
		RouteID: route.RouteID, CredentialID: "origin", UpstreamModel: route.EffectiveUpstreamModel(),
	}}
	step := &ExecuteStep{Transport: transport, Bridge: testProtocolBridge{}, OAuthPool: pool, ResponseAnchors: anchors}
	req := executeTestRequest(httptest.NewRecorder(), []*domain.RouteCandidate{route})
	req.ClientProtocol = domain.ProtocolOpenAIResponses
	req.Subject = &identity.Subject{TenantID: "tenant", APIKeyID: "key"}
	req.Envelope.ClientBody = []byte(`{"input":"continue","previous_response_id":"resp_first"}`)
	if err := step.Execute(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if len(pool.pinRequests) != 1 || pool.pinRequests[0] != "origin" || pool.strategyHit != 0 {
		t.Fatalf("pin requests=%v, pool strategy calls=%d", pool.pinRequests, pool.strategyHit)
	}
}

func TestResponsesSyncUsesActualBodyType(t *testing.T) {
	const body = `{"id":"resp_first","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"Hello"}]}],"usage":{"input_tokens":7,"output_tokens":3}}`
	for _, tc := range []struct{ name, payload string }{
		{"mislabeled JSON", " \n" + body},
		{"SSE", ": ping\n\nevent: response.completed\ndata: {\"type\":\"response.completed\",\"response\":" + body + "}\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := newStreamReq()
			req.CapabilityType, req.IsStream = domain.CapabilityChat, false
			req.ClientProtocol, req.Candidate.Protocol = domain.ProtocolOpenAIResponses, domain.ProtocolOpenAIResponses
			req.Envelope = &RequestEnvelope{W: w}
			resp := sseResp(tc.payload)
			resp.Headers.Set("Content-Type", "text/event-stream")
			dc := genTestDC()
			defer dc.stop()
			if err := newExecuteStepForTests().relay(dc, req, resp, time.Now()); err != nil {
				t.Fatal(err)
			}
			if w.Header().Get("Content-Type") != "application/json" || !strings.Contains(w.Body.String(), "Hello") ||
				req.TokenUsage.PromptTokens != 7 || req.TokenUsage.CompletionTokens != 3 || req.responsesAnchorID != "resp_first" {
				t.Fatalf("response=%s, usage=%+v, anchor=%q", w.Body.String(), req.TokenUsage, req.responsesAnchorID)
			}
		})
	}
}

func TestResponsesReasoningOnlyIsNotSuccessful(t *testing.T) {
	const body = `{"id":"resp_first","status":"completed","output":[{"type":"reasoning","summary":[]}],"usage":{"input_tokens":7,"output_tokens":3}}`
	for _, stream := range []bool{false, true} {
		w := httptest.NewRecorder()
		req := newStreamReq()
		req.CapabilityType, req.IsStream = domain.CapabilityChat, stream
		req.ClientProtocol, req.Candidate.Protocol = domain.ProtocolOpenAIResponses, domain.ProtocolOpenAIResponses
		req.Envelope = &RequestEnvelope{W: w}
		resp := jsonResp(body)
		if stream {
			resp = sseResp("data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"thinking\"}\n\n" +
				"data: {\"type\":\"response.completed\",\"response\":" + body + "}\n\n")
		}
		dc := genTestDC()
		err := newExecuteStepForTests().relay(dc, req, resp, time.Now())
		dc.stop()
		if req.ProviderTerminalState != domain.ProviderTerminalFailed || req.ErrorCode != "upstream_empty_response" ||
			req.TokenUsage.PromptTokens != 7 || strings.Contains(w.Body.String(), "response.completed") {
			t.Fatalf("stream=%t terminal=%s err=%v code=%s usage=%+v body=%s",
				stream, req.ProviderTerminalState, err, req.ErrorCode, req.TokenUsage, w.Body.String())
		}
		if stream && !strings.Contains(w.Body.String(), "response.failed") {
			t.Fatalf("committed stream did not receive a failure: %s", w.Body.String())
		}
	}
}
