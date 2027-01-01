package serving

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	corebridge "xiaodou/dai/internal/ai/core/bridge"
	"xiaodou/dai/internal/ai/domain"
)

func TestGeminiFinalImagesAreTheOnlyBillingEvidence(t *testing.T) {
	const a = `{"inlineData":{"mimeType":"image/png","data":"AQID"}}`
	const b = `{"inline_data":{"mime_type":"image/png","data":"BAUG"}}`
	const thought = `{"thought":true,"inlineData":{"mimeType":"image/png","data":"BwgJ"}}`
	const file = `{"fileData":{"mimeType":"image/png","fileUri":"gs://fixture/output"}}`
	const svg = `{"inlineData":{"mimeType":"image/svg+xml","data":"PHN2Zy8+"}}`
	for _, tc := range []struct {
		name, parts string
		count       int
	}{
		{"thought", thought, 0}, {"intermediate", thought + "," + a, 1}, {"file reference", file, 0},
		{"mirror", file + "," + a, 1}, {"two final", a + "," + b, 2}, {"preview", a + "," + svg, 1},
		{"repeated", a + "," + a, 1}, {"two candidates", a + `]}},{"content":{"parts":[` + a, 2},
		{"embedded image", `{"fileData":{"mimeType":"image/png","fileUri":"data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="}}`, 1},
		{"invalid embedded image", `{"fileData":{"mimeType":"image/png","fileUri":"data:image/png;base64,AQID"}}`, 0},
		{"empty", `{"inlineData":{"mimeType":"image/png","data":"  "}}`, 0},
		{"non-image", `{"inlineData":{"mimeType":"audio/wav","data":"AQID"}}`, 0},
		{"untrusted link", `{"url":"https://example.invalid/poll"}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := imageRelayReq(false)
			req.ClientProtocol = domain.ProtocolGeminiGenerate
			req.Candidate.Protocol = req.ClientProtocol
			req.TokenUsage.ImageCount = 8
			dc := genTestDC()
			defer dc.stop()
			raw := `{"candidates":[{"content":{"parts":[` + tc.parts + `]}}]}`
			if err := newExecuteStepForTests().executeImageRelay(dc, req, jsonResp(raw), httptest.NewRecorder(), time.Now()); err != nil {
				t.Fatal(err)
			}
			d := DecideCompletion(req)
			if req.TokenUsage.ImageCount != tc.count || d.Billable != (tc.count > 0) {
				t.Fatalf("count=%d, decision=%+v", req.TokenUsage.ImageCount, d)
			}
		})
	}
}

type geminiImageFixtureBridge struct{ testProtocolBridge }

func (geminiImageFixtureBridge) PrepareRequest(_ *Request, body []byte) (corebridge.PreparedRequest, error) {
	return corebridge.PreparedRequest{Body: body}, nil
}

func TestGeminiUnavailableImageIsNotRetriedOrBilled(t *testing.T) {
	first, second := runtimeCandidate("one"), runtimeCandidate("two")
	first.Protocol, second.Protocol = domain.ProtocolGeminiGenerate, domain.ProtocolGeminiGenerate
	req := executeTestRequest(httptest.NewRecorder(), []*domain.RouteCandidate{first, second})
	req.CapabilityType = domain.CapabilityImage
	req.ClientProtocol = domain.ProtocolOpenAIImages
	req.Envelope.ClientBody = []byte(`{"model":"test","prompt":"test"}`)
	transport := &sequenceTransport{responses: []*UpstreamResponse{jsonResp(`{"candidates":[{"content":{"parts":[{"fileData":{"mimeType":"image/png","fileUri":"gs://fixture/final"}}]}}]}`)}}
	step := &ExecuteStep{Transport: transport, Bridge: geminiImageFixtureBridge{}, Budget: RetryBudget{MaxAttempts: 2}}
	err := step.Execute(context.Background(), req)
	var api *APIError
	if !errors.As(err, &api) || api.Status != 502 || api.Code != "image_output_unavailable" || transport.calls != 1 || DecideCompletion(req).Billable {
		t.Fatalf("err=%v calls=%d decision=%+v", err, transport.calls, DecideCompletion(req))
	}
}
