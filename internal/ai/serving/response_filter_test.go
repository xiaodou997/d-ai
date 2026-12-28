package serving

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"xiaodou/dai/internal/ai/clientruntime"
	"xiaodou/dai/internal/ai/domain"
)

func TestFilteredResponseIsDeliveredWithoutReplayOrCharge(t *testing.T) {
	const body = `{"status":"incomplete","incomplete_details":{"reason":"content_filter"},"output":[{"type":"message","content":[{"type":"refusal","refusal":"cannot comply"}]}],"usage":{"input_tokens":11,"output_tokens":3}}`
	for _, tc := range []struct {
		name        string
		stream, sse bool
	}{
		{"json", false, false}, {"stream", true, true}, {"sse to sync", false, true},
	} {
		for _, client := range []domain.UpstreamProtocol{domain.ProtocolOpenAIResponses, domain.ProtocolAnthropicMessages} {
			t.Run(tc.name+"/"+string(client), func(t *testing.T) {
				first, second := runtimeCandidate("first"), runtimeCandidate("second")
				first.Protocol, second.Protocol = domain.ProtocolOpenAIResponses, domain.ProtocolOpenAIResponses
				response := jsonResp(body)
				if tc.sse {
					response = sseResp(`event: response.incomplete
data: {"type":"response.incomplete","response":` + body + "}\n\n")
					response.Headers.Set("Content-Type", "text/event-stream")
				}
				tr := &sequenceTransport{responses: []*UpstreamResponse{response, jsonResp(`{"status":"completed","output":[]}`)}}
				w := httptest.NewRecorder()
				req := executeTestRequest(w, []*domain.RouteCandidate{first, second})
				req.IsStream = tc.stream
				req.ClientProtocol = client
				req.Envelope.ClientBody = []byte(`{"model":"public-model","input":"hello","messages":[{"role":"user","content":"hello"}]}`)
				step := &ExecuteStep{Bridge: testProtocolBridge{}, Transport: tr, Budget: RetryBudget{MaxAttempts: 2}}
				sealed := 0
				step.CompletionRecorder = sealRecorderFunc(func(_ context.Context, r *Request) error {
					sealed++
					if r.FailureReason != domain.FailureContentFiltered || !ShouldVoidBilling(r) || strings.Contains(w.Body.String(), "cannot comply") {
						t.Fatal("filtered response was billable or forwarded before persistence")
					}
					return nil
				})
				err := step.Execute(context.Background(), req)
				if err != nil || tr.calls != 1 || sealed != 1 || !ShouldVoidBilling(req) || req.TokenUsage.PromptTokens != 11 || strings.Count(w.Body.String(), "cannot comply") != 1 {
					t.Fatalf("calls=%d sealed=%d err=%v status=%s body=%s", tr.calls, sealed, err, req.ProviderTerminalState, w.Body.String())
				}
				if client == domain.ProtocolAnthropicMessages && !strings.Contains(w.Body.String(), `"stop_reason":"refusal"`) {
					t.Fatal(w.Body.String())
				}
				if client == domain.ProtocolOpenAIResponses && !strings.Contains(w.Body.String(), `"reason":"content_filter"`) {
					t.Fatal(w.Body.String())
				}
			})
		}
	}
}

func TestFilteredResponseHTTPErrorIsNotAnAccountFault(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusForbidden} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			req := codexPoolRequest(httptest.NewRecorder())
			pool := &recordingOAuthPool{credentials: []*domain.OAuthCredential{codexCredential("id1"), codexCredential("id2")}}
			effect := clientruntime.CredentialEffectNone
			if status == http.StatusForbidden {
				effect = clientruntime.CredentialEffectCooldown
			}
			rt := &recordingClientRuntime{exchanges: []*clientruntime.Exchange{
				clientExchange(status, effect, `{"error":{"code":"content_policy_violation","message":"secret"}}`),
				clientExchange(http.StatusOK, clientruntime.CredentialEffectNone, `{"id":"resp_1","output":[]}`),
			}}
			step := &ExecuteStep{Transport: &sequenceTransport{}, ClientRuntime: rt, Bridge: testProtocolBridge{}, OAuthPool: pool, Budget: RetryBudget{MaxAttempts: 2}}
			err := step.Execute(context.Background(), req)
			normalizePipelineError(req, err)
			if err == nil || strings.Contains(err.Error(), "secret") || len(rt.invocations) != 1 || len(req.Attempts) != 1 || req.Attempts[0].Outcome != ResultClientError || req.Attempts[0].CooldownEntered || req.FailureReason != domain.FailureContentFiltered || !ShouldVoidBilling(req) {
				t.Fatalf("calls=%d err=%v reason=%s", len(rt.invocations), err, req.FailureReason)
			}
		})
	}
	for _, raw := range []string{`{"error":{"type":"policy_error"}}`, `{"error":{"message":"content_policy_violation"}}`, `{"error":{"code":"invalid_api_key"}}`} {
		if o := ClassifyResponse(http.StatusForbidden, nil, raw, nil); o.Status == ResultClientError {
			t.Fatalf("misclassified %s", raw)
		}
	}
}
