package serving

import (
	"encoding/json"
	"net/http"
	"strings"

	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/formats"
)

// OpenAI can report a quota error after returning HTTP 200. Only inspect
// structured errors, never assistant content or human-readable messages.
func observeStreamQuota(req *Request, outcome formats.StreamOutcome, data []byte, headers http.Header) {
	if outcome.State != domain.ProviderTerminalFailed || req.Candidate == nil {
		return
	}
	switch req.Candidate.Protocol {
	case domain.ProtocolOpenAIResponses, domain.ProtocolOpenAIChat:
	default:
		return
	}
	var frame struct {
		Status   json.RawMessage `json:"status"`
		Error    json.RawMessage `json:"error"`
		Response struct {
			Error json.RawMessage `json:"error"`
		} `json:"response"`
	}
	if json.Unmarshal(data, &frame) != nil {
		return
	}
	if status := strings.Trim(string(frame.Status), "\""); len(status) == 3 && (status[0] == '4' || status[0] == '5') && status != "429" {
		return
	}
	raw := frame.Error
	if formats.ErrorFieldIsPresent(frame.Response.Error) {
		raw = frame.Response.Error
	}
	if !formats.ErrorFieldIsPresent(raw) && outcome.Event == "error" {
		raw = data
	}
	var detail struct {
		Code string `json:"code"`
		Type string `json:"type"`
	}
	_ = json.Unmarshal(raw, &detail)
	const limit = "usage_limit_reached"
	if !strings.EqualFold(detail.Type, limit) && !strings.EqualFold(detail.Code, limit) {
		return
	}
	effective := ClassifyResponse(http.StatusTooManyRequests, headers, `{"error":`+string(raw)+"}", nil)
	effective.ErrorCode = limit
	if req.streamQuota != nil {
		effective.RetryAt = max(effective.RetryAt, req.streamQuota.RetryAt)
	}
	req.streamQuota = &effective
	req.UpstreamErrorCode = limit
	// Post-output failures may be sealed before runAttempt returns.
	if n := len(req.Attempts); n > 0 {
		req.Attempts[n-1].Outcome = effective.Status
		req.Attempts[n-1].UpstreamErrorCode = limit
	}
}

// Chat has no follow-up response.failed snapshot. Other metadata between
// a bare error and the failure snapshot must not be treated as a terminal.
func streamFailureTerminal(dc *deadlineController, req *Request, outcome formats.StreamOutcome) bool {
	if outcome.BareError {
		if req.streamQuota != nil {
			if req.Candidate.Protocol == domain.ProtocolOpenAIChat {
				return true
			}
			dc.limitQuotaTail()
		}
		return false
	}
	return outcome.State == domain.ProviderTerminalFailed || outcome.State == domain.ProviderTerminalIncomplete || outcome.State == domain.ProviderTerminalCancelled
}
