package serving

import (
	"context"
	"net/http"
	"slices"
	"time"

	"xiaodou/dai/internal/ai/domain"
)

// The model manifest is fetched with each pool member's own access token.
// A positive observation is bound to that credential revision and expires.
func (s *ExecuteStep) ultraFastCandidates(ctx context.Context, req *Request) (map[string]domain.CredentialModelCatalog, error) {
	if req.ServiceTier != domain.ServiceTierUltraFast {
		return nil, nil
	}
	if req.ClientProtocol != domain.ProtocolOpenAIResponses || req.CapabilityType != domain.CapabilityChat {
		return nil, apiError(400, "invalid_service_tier", "Ultra Fast requires a Codex Responses request")
	}
	if _, pinned := s.OAuthPool.(PinnedCredentialSelector); !pinned || s.ClientRuntime == nil || s.CredentialModels == nil {
		return nil, apiError(503, "ultrafast_entitlement_unknown", "Ultra Fast entitlement discovery is unavailable")
	}
	byPool := make(map[string]map[string]domain.CredentialModelCatalog)
	proofs := make(map[string]domain.CredentialModelCatalog)
	var eligible []*domain.RouteCandidate
	unknown := false
	now := time.Now().UnixMilli()
	for _, cand := range req.Candidates {
		if !s.usesClientRuntime(cand) || cand.FixedProviderType != domain.FixedProviderCodex || cand.Protocol != domain.ProtocolOpenAIResponses {
			continue
		}
		if snapshot, ok := req.BillingSnapshots[cand.Key()]; !ok || snapshot.ServiceTier != domain.ServiceTierUltraFast {
			return nil, apiError(http.StatusPaymentRequired, "ultrafast_price_missing", "Ultra Fast requires retail and upstream prices")
		}
		accounts, read := byPool[cand.PoolID]
		if !read {
			var err error
			accounts, err = s.CredentialModels.ReadCredentialModels(ctx, cand.PoolID)
			if err != nil {
				return nil, apiErrorWithCause(503, "ultrafast_entitlement_unknown", "Unable to verify Ultra Fast entitlement", err)
			}
			byPool[cand.PoolID] = accounts
		}
		card := accounts[cand.CredentialID]
		if cand.CredentialID == "" || (card.Source != "live" && card.Source != "cache") || card.ValidUntil <= now {
			unknown = true
			continue
		}
		if !slices.Contains(card.UltraFastModels, cand.EffectiveUpstreamModel()) {
			continue
		}
		proofs[cand.Key()] = card
		eligible = append(eligible, cand)
	}
	if len(eligible) == 0 {
		if unknown {
			return nil, apiError(503, "ultrafast_entitlement_unknown", "Ultra Fast entitlement has not been confirmed yet")
		}
		return nil, apiError(403, "ultrafast_unavailable", "No eligible Codex account offers Ultra Fast for this model")
	}
	req.Candidates = eligible
	return proofs, nil
}

func validUltraFastCredential(proof domain.CredentialModelCatalog, credential *domain.OAuthCredential, now int64) bool {
	return credential != nil && proof.CredentialID == credential.ID && proof.TokenVersion == credential.TokenVersion && now < proof.ValidUntil
}
