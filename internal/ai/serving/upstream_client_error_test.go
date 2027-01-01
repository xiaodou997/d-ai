package serving

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"xiaodou/dai/internal/ai/domain"
)

func TestAllowlistedBadRequestCodesDoNotLeakUpstreamDetails(t *testing.T) {
	for _, tc := range []struct{ field, want string }{
		{`"code":"unsupported_parameter"`, "unsupported_parameter"},
		{`"code":"invalid_function_parameters"`, "invalid_function_parameters"},
		{`"code":"context_length_exceeded"`, "context_length_exceeded"},
		{`"type":"unsupported_parameter"`, "upstream_error"},
		{`"code":"internal_request_123"`, "upstream_error"},
		{`"code":"unsupported_parameter:private"`, "upstream_error"},
		{`"code":null`, "upstream_error"},
		{`"code":{"value":"unsupported_parameter"}`, "upstream_error"},
		{`"code":"content_policy_violation"`, "content_filtered"},
	} {
		cand := runtimeCandidate("one")
		resp := jsonResp(fmt.Sprintf(`{"error":{%s,"message":"private unsupported_parameter","param":"private"}}`, tc.field))
		resp.StatusCode = 400
		transport := &sequenceTransport{responses: []*UpstreamResponse{resp}}
		req := executeTestRequest(httptest.NewRecorder(), []*domain.RouteCandidate{cand})
		step := &ExecuteStep{Bridge: testProtocolBridge{}, Transport: transport, Budget: RetryBudget{MaxAttempts: 2}}
		err := step.Execute(context.Background(), req)
		var api *APIError
		if !errors.As(err, &api) || api.Status != 400 || api.Code != tc.want || strings.Contains(api.Message, "private") || transport.calls != 1 || DecideCompletion(req).Billable {
			t.Fatalf("field=%s err=%v calls=%d", tc.field, err, transport.calls)
		}
	}
}

func TestModelRejectionIsNotARateLimit(t *testing.T) {
	for _, tc := range []struct {
		code   string
		status int
		want   ResultStatus
	}{
		{"model_not_found", 404, ResultModelError}, {"unsupported_model", 404, ResultModelError},
		{"rate_limit_exceeded", 429, ResultRateLimited}, {"usage_limit_reached", 429, ResultQuotaExhausted},
	} {
		resp := jsonResp(fmt.Sprintf(`{"error":{"code":%q}}`, tc.code))
		resp.StatusCode = 429
		resp.Headers.Set("Retry-After", "90")
		tr := &sequenceTransport{responses: []*UpstreamResponse{resp}}
		req := executeTestRequest(httptest.NewRecorder(), []*domain.RouteCandidate{runtimeCandidate("one")})
		step := &ExecuteStep{Bridge: testProtocolBridge{}, Transport: tr, Budget: RetryBudget{MaxAttempts: 1}}
		err := step.Execute(context.Background(), req)
		var api *APIError
		if !errors.As(err, &api) || api.Status != tc.status || len(req.Attempts) != 1 || req.Attempts[0].Outcome != tc.want || req.Attempts[0].HTTPStatus != 429 {
			t.Fatalf("%s err=%v attempts=%+v", tc.code, err, req.Attempts)
		}
		if tc.status == 404 && (api.Code != "model_not_found" || req.Attempts[0].RetryAt != 0) {
			t.Fatalf("%s %v", tc.code, api)
		}
	}
}

func TestModelDenialDoesNotHideFailoverOrServiceOutage(t *testing.T) {
	for _, tc := range []struct{ status, want int }{{200, 200}, {503, 502}, {429, 429}} {
		first := jsonResp(`{"error":{"code":"model_not_found"}}`)
		first.StatusCode = 429
		last := jsonResp(`{"error":{"code":"model_not_found"}}`)
		if tc.status == 200 {
			last = jsonResp(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
		}
		if tc.status == 429 {
			last = jsonResp(`{"error":{"code":"rate_limit_exceeded"}}`)
		}
		last.StatusCode = tc.status
		tr := &sequenceTransport{responses: []*UpstreamResponse{first, last}}
		one, two := runtimeCandidate("one"), runtimeCandidate("two")
		two.GroupRank = 1
		req := executeTestRequest(httptest.NewRecorder(), []*domain.RouteCandidate{one, two})
		step := &ExecuteStep{Bridge: testProtocolBridge{}, Transport: tr, Budget: RetryBudget{MaxAttempts: 2}}
		err := step.Execute(context.Background(), req)
		if tr.calls != 2 {
			t.Fatalf("calls=%d err=%v", tr.calls, err)
		}
		if tc.want == 200 {
			if err != nil || req.RequestStatus != domain.RequestSuccess {
				t.Fatal(err, req.RequestStatus)
			}
		} else {
			var api *APIError
			if !errors.As(err, &api) || api.Status != tc.want {
				t.Fatalf("want %d got %v", tc.want, err)
			}
		}
	}
}
