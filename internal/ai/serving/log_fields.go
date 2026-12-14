package serving

import (
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"strings"
)

func requestLogFields(req *Request, extra ...zap.Field) []zap.Field {
	fields := make([]zap.Field, 0, len(extra)+3)
	if req != nil {
		if req.RequestID != "" {
			fields = append(fields, zap.String("request_id", req.RequestID))
		}
		if subject := req.RuntimeSubject(); subject != nil {
			if subject.TenantID != "" {
				fields = append(fields, zap.String("tenant_id", subject.TenantID))
			}
			if subject.UserID != "" {
				fields = append(fields, zap.String("user_id", subject.UserID))
			}
		}
	}
	fields = append(fields, MetadataLogFields(extra...)...)
	return fields
}

// MetadataLogFields prevents raw errors, bodies, headers and capability URLs
// from escaping the consent boundary into unscoped server log retention.
func MetadataLogFields(extra ...zap.Field) []zap.Field {
	fields := make([]zap.Field, 0, len(extra))
	for _, f := range extra {
		key := strings.ToLower(f.Key)
		if f.Type == zapcore.ErrorType || strings.Contains(key, "body") || strings.Contains(key, "header") || strings.Contains(key, "url") {
			continue
		}
		switch key {
		case "error", "transport_error", "upstream_request", "request_summary", "response", "content", "prompt", "messages", "conversation_id":
			continue
		}
		fields = append(fields, f)
	}
	return fields
}
