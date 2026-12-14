package serving

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"xiaodou/dai/internal/ai/domain"
)

func TestExecuteRechecksAuthorityBeforeEveryUpstreamAttempt(t *testing.T) {
	for _, denyAt := range []int{1, 2} {
		t.Run(map[int]string{1: "initial", 2: "failover"}[denyAt], func(t *testing.T) {
			transport := &sequenceTransport{responses: []*UpstreamResponse{
				{StatusCode: http.StatusBadGateway, Headers: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"failed"}}`))},
				jsonResp(`{"choices":[{"message":{"content":"must not run"}}]}`),
			}}
			limit := 10
			limiter := &recordingUpstreamLimiter{}
			req := executeTestRequest(httptest.NewRecorder(), []*domain.RouteCandidate{
				{RouteID: "r1", EndpointID: "u1", UpstreamConcurrencyLimit: &limit, ModelCode: "public-model", UpstreamModel: "upstream-model", Protocol: domain.ProtocolOpenAIChat, Timeouts: domain.DefaultRouteTimeouts(domain.CapabilityChat)},
				{RouteID: "r2", EndpointID: "u2", UpstreamConcurrencyLimit: &limit, ModelCode: "public-model", UpstreamModel: "upstream-model", Protocol: domain.ProtocolOpenAIChat, Timeouts: domain.DefaultRouteTimeouts(domain.CapabilityChat)},
			})
			checks := 0
			req.BeforeAttempt = func(context.Context) error {
				checks++
				if checks == denyAt {
					return errors.New("permission revoked")
				}
				return nil
			}
			step := &ExecuteStep{Transport: transport, Bridge: testProtocolBridge{}, Budget: RetryBudget{MaxAttempts: 2}, UpstreamLimiter: limiter}
			err := step.Execute(t.Context(), req)
			var api *APIError
			if !errors.As(err, &api) || api.Status != 403 || api.Code != "workspace_access_changed" {
				t.Fatalf("guard error: %v", err)
			}
			if checks != denyAt || transport.calls != denyAt-1 {
				t.Fatalf("checks=%d calls=%d", checks, transport.calls)
			}
			if len(limiter.accounts) != len(limiter.released) {
				t.Fatalf("slot leaked: acquired=%v released=%v", limiter.accounts, limiter.released)
			}
		})
	}
}
