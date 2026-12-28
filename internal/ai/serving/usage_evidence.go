package serving

import (
	"encoding/json"
	"strings"

	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/formats"
)

func observeReportedUsage(req *Request, data []byte, event string) {
	if req == nil || req.Candidate == nil || !domain.UsesReportedTokenBilling(req.CapabilityType) {
		return
	}
	req.UsageEvidence = formats.ObserveUsage(req.UsageEvidence, data, event, req.Candidate.Protocol, req.CapabilityType)
	ApplyReportedUsage(req)
}

// ApplyReportedUsage is also called at settlement, so stale estimates or
// bridge-generated placeholder counters cannot enter the ledger.
func ApplyReportedUsage(req *Request) {
	if req == nil || !domain.UsesReportedTokenBilling(req.CapabilityType) {
		return
	}
	req.TokenUsage = req.UsageEvidence.Tokens()
	req.TokenCountSource = domain.TokenUsageSourceMissing
	if req.UsageEvidence.Reported() {
		req.TokenCountSource = domain.TokenUsageSourceUpstream
	}
}

func resetAttemptUsage(req *Request) {
	if !domain.UsesReportedTokenBilling(req.CapabilityType) {
		req.TokenUsage.ImageCount = 0
		req.TokenUsage.VideoSeconds = 0
		req.MediaUsageConfirmed = false
	}
	req.UsageEvidence = domain.UsageEvidence{}
	ApplyReportedUsage(req)
	req.RequestStatus = ""
	req.HTTPStatus = 0
	req.FirstTokenMs = 0
	req.ProviderTerminalState = domain.ProviderTerminalUnknown
	req.ClientDeliveryState = domain.ClientDeliveryUnknown
	req.CancellationOrigin = domain.CancellationNone
	req.ResponseSummaryState = domain.ResponseSummaryUnavailable
	req.AuditResponseMessage = nil
	req.responsesAnchorID = ""
	req.UpstreamErrorCode = ""
	req.streamQuota = nil
	req.FailureReason = ""
	req.UpstreamResponseBody = nil
	req.ErrorCode, req.ErrorMessage, req.InternalErrorDetail, req.FailedStep, req.BillingReason = "", "", "", "", ""
}

// LoggedReasoningEffort resolves the caller's requested mode after routing.
// Only a matching upstream model may turn the experimental object into a
// persistent label. Never modify the request or billing based on this hint.
func (req *Request) LoggedReasoningEffort() string {
	if req.ClientProtocol != domain.ProtocolOpenAIResponses || req.Candidate == nil ||
		req.Candidate.Protocol != domain.ProtocolOpenAIResponses || req.Envelope == nil ||
		!strings.EqualFold(strings.TrimSpace(req.Candidate.EffectiveUpstreamModel()), "gpt-6.3-astra") {
		return req.ReasoningEffort
	}
	var body struct {
		Reasoning struct {
			Experimental struct {
				Persistent *struct{} `json:"persistent"`
			} `json:"experimental"`
		} `json:"reasoning"`
	}
	if json.Unmarshal(req.Envelope.ClientBody, &body) == nil && body.Reasoning.Experimental.Persistent != nil {
		return "persistent"
	}
	return req.ReasoningEffort
}
