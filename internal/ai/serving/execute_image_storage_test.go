package serving

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"xiaodou/dai/internal/ai/domain"
)

type failedImageStorage struct{}

func (failedImageStorage) NormalizeImageResponse(context.Context, []byte, string) ([]byte, error) {
	return nil, errors.New("image storage unavailable")
}

func TestImageStorageFailureDoesNotGenerateAgain(t *testing.T) {
	transport := &sequenceTransport{responses: []*UpstreamResponse{
		jsonResp(`{"data":[{"b64_json":"generated-image"}]}`),
		jsonResp(`{"data":[{"b64_json":"must-not-generate-again"}]}`),
	}}
	req := executeTestRequest(httptest.NewRecorder(), []*domain.RouteCandidate{
		{RouteID: "r1", EndpointID: "u1", ModelCode: "image", UpstreamModel: "image", Protocol: domain.ProtocolOpenAIImages, Timeouts: domain.DefaultRouteTimeouts(domain.CapabilityImage)},
		{RouteID: "r2", EndpointID: "u2", ModelCode: "image", UpstreamModel: "image", Protocol: domain.ProtocolOpenAIImages, Timeouts: domain.DefaultRouteTimeouts(domain.CapabilityImage)},
	})
	req.CapabilityType = domain.CapabilityImage
	req.ClientProtocol = domain.ProtocolOpenAIImages
	req.Envelope.ClientBody = []byte(`{"model":"image","prompt":"cat"}`)
	step := &ExecuteStep{Transport: transport, Bridge: testProtocolBridge{}, ImageNormalizer: failedImageStorage{}, Budget: RetryBudget{MaxAttempts: 2}}
	if err := step.Execute(t.Context(), req); err == nil {
		t.Fatal("storage failure was ignored")
	}
	if transport.calls != 1 || len(req.Attempts) != 1 {
		t.Fatalf("storage failure triggered generation again: calls=%d attempts=%d", transport.calls, len(req.Attempts))
	}
}
