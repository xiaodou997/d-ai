package gateway

import (
	"context"
	"net/http"

	"go.uber.org/zap"
	"xiaodou/dai/internal/ai/core/identity"
	"xiaodou/dai/internal/ai/domain"
)

type CodexCatalog interface {
	ListCodexModels(context.Context, identity.Subject) ([]domain.CodexCatalogEntry, error)
}

func (s *Gateway) handleCodexModels(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	auth, ok := runtimeAuthFromContext(r.Context())
	if !ok {
		writeOpenAIError(w, 401, "Invalid API key.", "invalid_api_key", "invalid_api_key")
		return
	}
	if s.codexCatalog == nil {
		writeOpenAIError(w, 503, "Model catalog unavailable.", "server_error", "catalog_unavailable")
		return
	}
	entries, err := s.codexCatalog.ListCodexModels(r.Context(), auth.Subject)
	if err != nil {
		s.logger.Error("list Codex models failed", zap.Error(err))
		writeOpenAIError(w, 500, "Failed to list models.", "server_error", "catalog_error")
		return
	}
	models := make([]map[string]any, 0, len(entries))
	for i, entry := range entries {
		modes := []string{"text"}
		if entry.Limits.ImageInput {
			modes = append(modes, "image")
		}
		levels := entry.Limits.ReasoningLevels
		if levels == nil {
			levels = []domain.CodexReasoningLevel{}
		}
		model := map[string]any{
			"slug": entry.Slug, "display_name": entry.Slug, "supported_in_api": true, "visibility": "list", "priority": i,
			"shell_type": "unified_exec", "supported_reasoning_levels": levels, "service_tiers": []string{},
			"support_verbosity": false, "experimental_supported_tools": []string{}, "input_modalities": modes,
			"truncation_policy": map[string]any{"mode": "tokens", "limit": 10000},
			"base_instructions": "You are a coding assistant. Help the user with their software project.",
		}
		if entry.Limits.DefaultEffort != "" {
			model["default_reasoning_level"] = entry.Limits.DefaultEffort
		}
		if entry.Limits.UltraFast {
			model["service_tiers"] = []map[string]string{{"id": "ultrafast", "name": "Ultra Fast", "description": "Priority processing with dedicated Ultra Fast pricing."}}
		}
		if entry.Limits.ContextWindow > 0 {
			model["context_window"] = entry.Limits.ContextWindow
			model["max_context_window"] = entry.Limits.ContextWindow
		}
		models = append(models, model)
	}
	writeJSON(w, 200, map[string]any{"models": models})
}
