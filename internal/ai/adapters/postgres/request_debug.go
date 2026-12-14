package postgres

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/serving"
	workspaceapp "xiaodou/dai/internal/ai/workspace/application"
)

const maxDebugBytes = 1 << 20

// Legacy filters are intentionally fail-closed. Only owner-issued, named
// administrator grants can authorize capture through DiagnosticCapture.
func (s *RequestStore) StartDebug(context.Context, domain.DebugSessionInput, string) (domain.DebugSession, error) {
	return domain.DebugSession{}, domain.ErrForbidden
}
func (s *RequestStore) DebugPayload(context.Context, string) (json.RawMessage, error) {
	return nil, domain.ErrForbidden
}
func scrubDebug(v any) any {
	switch x := v.(type) {
	case map[string]any:
		mediaType, _ := x["type"].(string)
		for key, value := range x {
			if (mediaType == "image_generation_call" && key == "result") || (mediaType == "base64" && key == "data") || key == "bytesBase64Encoded" {
				x[key] = "[MEDIA OMITTED]"
				continue
			}
			name := strings.ToLower(strings.ReplaceAll(key, "-", "_"))
			switch name {
			case "authorization", "proxy_authorization", "api_key", "x_api_key", "access_token", "refresh_token", "password", "cookie", "set_cookie", "apikey", "accesstoken", "refreshtoken", "client_secret", "clientsecret":
				x[key] = "[REDACTED]"
			case "b64_json", "inline_data", "inlinedata":
				delete(x, key)
			default:
				if str, ok := value.(string); ok && strings.HasPrefix(str, "data:") {
					x[key] = "[MEDIA OMITTED]"
				} else {
					x[key] = scrubDebug(value)
				}
			}
		}
		return x
	case []any:
		for i := range x {
			x[i] = scrubDebug(x[i])
		}
		return x
	case string:
		if strings.HasPrefix(x, "data:") {
			return "[MEDIA OMITTED]"
		}
		return serving.RedactCredentialText(x)
	default:
		return v
	}
}

func (s *RequestStore) CaptureDebug(parent context.Context, req *serving.Request) {
	if s.diagnostics == nil || req == nil || !req.CaptureBody || len(req.DiagnosticGrantIDs) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 3*time.Second)
	defer cancel()
	var requestBody []byte
	if req.Envelope != nil {
		requestBody = req.Envelope.ClientBody
	}
	response := req.AuditResponseMessage
	if len(response) == 0 {
		response = req.UpstreamResponseBody
	}
	payload := map[string]any{"request_id": req.RequestID}
	if len(requestBody)+len(response) <= maxDebugBytes {
		for key, raw := range map[string][]byte{"request": requestBody, "response": response} {
			var value any
			if json.Unmarshal(raw, &value) == nil {
				payload[key] = scrubDebug(value)
			}
		}
	} else {
		payload["content_omitted"] = "payload exceeds 1 MiB"
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	// Optional diagnostics never block financial sealing or log private content.
	if err = s.diagnostics.Capture(ctx, req.RequestID, req.DiagnosticGrantIDs, workspaceapp.ScrubDiagnosticJSON(raw)); err != nil {
		s.logger.Warn("optional authorized diagnostic capture failed")
	}
}
