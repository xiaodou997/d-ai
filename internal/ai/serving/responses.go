package serving

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"go.uber.org/zap"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/routing"
)

func missingResponseAnchorError() *APIError {
	return apiError(http.StatusBadRequest, "previous_response_not_found",
		"The previous response is unavailable. Resend the full conversation without previous_response_id.")
}

func (s *ExecuteStep) applyResponsesContinuation(ctx context.Context, req *Request) error {
	if req.ClientProtocol != domain.ProtocolOpenAIResponses || req.CapabilityType != domain.CapabilityChat {
		return nil
	}
	var input struct {
		PreviousResponseID *string `json:"previous_response_id"`
	}
	if err := json.Unmarshal(req.Envelope.ClientBody, &input); err != nil {
		return apiError(http.StatusBadRequest, "invalid_request_error", "previous_response_id must be a string or null.")
	}
	if input.PreviousResponseID == nil {
		return nil
	}
	id := *input.PreviousResponseID
	subject := req.RuntimeSubject()
	if !validResponseAnchorID(id) || s.ResponseAnchors == nil || subject == nil {
		return missingResponseAnchorError()
	}
	anchor, err := s.ResponseAnchors.GetResponseAnchor(ctx, subject.TenantID, runtimeSubjectStickyKey(subject), id)
	if err != nil {
		return apiErrorWithCause(http.StatusServiceUnavailable, "response_state_unavailable", "The previous response could not be checked. Please retry.", err)
	}
	if anchor == nil {
		return missingResponseAnchorError()
	}
	for _, candidate := range req.Candidates {
		if candidate == nil || candidate.Protocol != domain.ProtocolOpenAIResponses ||
			candidate.RouteID != anchor.RouteID || candidate.EffectiveUpstreamModel() != anchor.UpstreamModel {
			continue
		}
		if candidate.IsPoolRoute() {
			if anchor.CredentialID == "" || (candidate.CredentialID != "" && candidate.CredentialID != anchor.CredentialID) {
				continue
			}
			if _, ok := s.OAuthPool.(PinnedCredentialSelector); !ok {
				continue
			}
		} else if anchor.CredentialID != "" || anchor.EndpointID == "" || candidate.EndpointID != anchor.EndpointID {
			continue
		}
		pinned := *candidate
		pinned.CredentialID = anchor.CredentialID
		req.Candidates = []*domain.RouteCandidate{&pinned}
		req.SetCandidate(&pinned)
		req.responsesContinuation = true
		return nil
	}
	return missingResponseAnchorError()
}

func validResponseAnchorID(id string) bool {
	return id != "" && len(id) <= 256 && strings.TrimSpace(id) == id
}

const reasoningOnlyResponseMessage = "The upstream response contained reasoning but no answer or tool call."

func checkResponsesSyncCompletion(req *Request, data []byte, status int) error {
	if req.ProviderTerminalState != domain.ProviderTerminalCompleted && req.ProviderTerminalState != domain.ProviderTerminalUnknown {
		return nil
	}
	reasoningOnly, err := noteResponsesCompletion(req, data, false)
	if err != nil {
		return &precommitError{cause: err, httpStatus: status, message: "The upstream Responses body was not valid JSON."}
	}
	if reasoningOnly {
		markProviderTerminal(req, domain.ProviderTerminalFailed)
		req.ErrorCode, req.ErrorMessage = "upstream_empty_response", reasoningOnlyResponseMessage
		return &precommitError{cause: errUpstreamEmpty, httpStatus: status, message: reasoningOnlyResponseMessage}
	}
	return nil
}

// noteResponsesCompletion observes the authoritative response snapshot, which
// supplies both the next continuation ID and evidence of a reasoning-only reply.
func noteResponsesCompletion(req *Request, data []byte, wrapped bool) (reasoningOnly bool, err error) {
	if req.Candidate.Protocol != domain.ProtocolOpenAIResponses || domain.IsResponsesCompactPath(req.ClientPath) {
		return false, nil
	}
	if wrapped {
		var frame struct {
			Response json.RawMessage `json:"response"`
		}
		if err := json.Unmarshal(data, &frame); err != nil || len(frame.Response) == 0 {
			return false, err
		}
		data = frame.Response
	}
	var snapshot struct {
		ID     string `json:"id"`
		Output []struct {
			Type    string `json:"type"`
			Content []struct {
				Text    string `json:"text"`
				Type    string `json:"type"`
				Refusal string `json:"refusal"`
			} `json:"content"`
		} `json:"output"`
	}
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return false, err
	}
	if req.ClientProtocol == domain.ProtocolOpenAIResponses && validResponseAnchorID(snapshot.ID) {
		req.responsesAnchorID = snapshot.ID
	}
	for _, item := range snapshot.Output {
		switch item.Type {
		case "reasoning":
			reasoningOnly = true
		case "message":
			for _, part := range item.Content {
				if part.Type == "refusal" || strings.TrimSpace(part.Text) != "" || strings.TrimSpace(part.Refusal) != "" {
					return false, nil
				}
			}
		default:
			return false, nil // A tool call or an extension is a usable output item.
		}
	}
	return reasoningOnly, nil
}

func (s *ExecuteStep) rememberResponseAnchor(req *Request) {
	subject := req.RuntimeSubject()
	candidate := req.Candidate
	if s.ResponseAnchors == nil || subject == nil || candidate == nil || req.responsesAnchorID == "" ||
		req.ProviderTerminalState != domain.ProviderTerminalCompleted {
		return
	}
	anchor := routing.ResponseAnchor{RouteID: candidate.RouteID, EndpointID: candidate.EndpointID, UpstreamModel: candidate.EffectiveUpstreamModel()}
	if candidate.IsPoolRoute() {
		if req.SelectedCredential == nil {
			return
		}
		anchor.CredentialID = req.SelectedCredential.ID
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := s.ResponseAnchors.SetResponseAnchor(ctx, subject.TenantID, runtimeSubjectStickyKey(subject), req.responsesAnchorID, anchor); err != nil {
		zap.L().Warn("unable to store Responses continuation", requestLogFields(req, zap.Error(err))...)
	}
}
