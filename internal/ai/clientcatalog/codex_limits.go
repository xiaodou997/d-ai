package clientcatalog

import (
	"context"
	"mime"
	"slices"
	"strings"

	"xiaodou/dai/internal/ai/clientruntime"
	"xiaodou/dai/internal/ai/domain"
)

// CodexPoolLimits reads the same credential revisions and expiry policy as
// routing. Unknown credentials do not grant premium routing.
func (s *Service) CodexPoolLimits(ctx context.Context, poolID string) (domain.CodexPoolSnapshot, error) {
	if s == nil || s.reader == nil {
		return domain.CodexPoolSnapshot{}, nil
	}
	refs, err := s.reader.ListModelCredentials(ctx, poolID)
	if err != nil {
		return domain.CodexPoolSnapshot{}, err
	}
	limits := make(map[string]domain.CodexModelLimits)
	unknown := false
	for _, ref := range refs {
		if ref.ProviderType != domain.FixedProviderCodex {
			// Other OAuth providers can be bridged. Their Codex capabilities
			// come from the binding declaration, not a Codex model inspection.
			unknown = true
			continue
		}
		result, _ := s.accountSnapshot(ref)
		if result.Source != "cache" && result.Source != "live" {
			unknown = true
			if s.supports(ref.ProviderType) {
				s.loadAccount(ctx, ref, false, false)
			}
			continue
		}
		for _, card := range result.Models {
			m := observedCodexLimits(card)
			m.UltraFast = codexUltraFast(card, result.verifiedCodexPlan)
			if prev, ok := limits[card.ID]; ok {
				m = prev.Intersect(m)
			}
			limits[card.ID] = m
		}
	}
	if unknown {
		for id, m := range limits {
			limits[id] = domain.CodexModelLimits{UltraFast: m.UltraFast}
		}
	}
	return domain.CodexPoolSnapshot{Models: limits, Complete: !unknown}, nil
}

func advertisesUltraFast(card clientruntime.ModelCard) bool {
	tiers, _ := card.Capabilities["service_tiers"].([]any)
	for _, item := range tiers {
		tier, ok := item.(map[string]any)
		if ok && tier["id"] == "ultrafast" {
			return true
		}
	}
	return false
}

func observedCodexLimits(card clientruntime.ModelCard) domain.CodexModelLimits {
	var out domain.CodexModelLimits
	if window, ok := card.Capabilities["context_window"].(float64); ok && window > 0 && window <= 2147483647 && window == float64(int64(window)) {
		out.ContextWindow = int64(window)
	}
	if modes, ok := card.Capabilities["input_modalities"].([]any); ok {
		for _, mode := range modes {
			raw, _ := mode.(string)
			mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(raw))
			if err == nil && (mediaType == "image" || strings.HasPrefix(mediaType, "image/")) {
				out.ImageInput = true
				break
			}
		}
	}
	levels, _ := card.Capabilities["supported_reasoning_levels"].([]any)
	preferred, _ := card.Capabilities["default_reasoning_level"].(string)
	seen := map[string]bool{}
	for _, raw := range levels {
		preset, _ := raw.(map[string]any)
		id, _ := preset["effort"].(string)
		if len(id) == 0 || len(id) > 64 || strings.Trim(id, "abcdefghijklmnopqrstuvwxyz0123456789_-") != "" || seen[id] {
			continue
		}
		seen[id] = true
		description, _ := preset["description"].(string)
		if strings.TrimSpace(description) == "" || len(description) > 512 {
			description = id
		}
		out.ReasoningLevels = append(out.ReasoningLevels, domain.CodexReasoningLevel{Effort: id, Description: description})
		if preferred == id {
			out.DefaultEffort = id
		}
	}
	// Stable order across account and route enumeration, including future efforts.
	order := []string{"none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra", "persistent"}
	slices.SortFunc(out.ReasoningLevels, func(a, b domain.CodexReasoningLevel) int {
		i, j := slices.Index(order, a.Effort), slices.Index(order, b.Effort)
		if i < 0 {
			i = len(order)
		}
		if j < 0 {
			j = len(order)
		}
		if i != j {
			return i - j
		}
		return strings.Compare(a.Effort, b.Effort)
	})
	return out
}

// Refresh plan evidence even when the model manifest returns HTTP 304. A plan
// downgrade can occur without a change to the model ETag.
func (s *Service) verifyCodexPlan(ctx context.Context, ref domain.CredentialModelIdentity, credential *domain.OAuthCredential, models []clientruntime.ModelCard) string {
	if ref.ProviderType != domain.FixedProviderCodex || !s.inspector.SupportsInspection(ref.ProviderType, clientruntime.InspectQuota) {
		return ""
	}
	for _, model := range models {
		if (model.ID == "gpt-6.2-sol" || model.ID == "gpt-6.2-astra") && !advertisesUltraFast(model) {
			quota, err := s.inspector.Inspect(ctx, clientruntime.Inspection{Provider: ref.ProviderType, Credential: clientruntime.SnapshotCredential(credential), Want: clientruntime.InspectQuota})
			if err == nil && quota.TokenVersion == ref.TokenVersion {
				return quota.CodexPlan
			}
			break
		}
	}
	return ""
}

var codexPlanAliases = strings.NewReplacer(" ", "", "-", "", "_", "")

func codexUltraFast(model clientruntime.ModelCard, verifiedPlan string) bool {
	if advertisesUltraFast(model) {
		return true
	}
	switch codexPlanAliases.Replace(strings.ToLower(verifiedPlan)) {
	case "pro", "chatgptpro", "pro200":
		return model.ID == "gpt-6.2-sol"
	case "promax", "pro500":
		return model.ID == "gpt-6.2-sol" || model.ID == "gpt-6.2-astra"
	default:
		return false
	}
}
