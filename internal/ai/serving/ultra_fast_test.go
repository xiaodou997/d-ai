package serving

import (
	"net/http/httptest"
	"testing"
	"time"
	"xiaodou/dai/internal/ai/clientruntime"
	"xiaodou/dai/internal/ai/domain"
)

func TestUltraFastSelectionRequiresFreshModelSpecificEntitlementAndPrices(t *testing.T) {
	now := time.Now()
	cand := accountModelCandidate("a", "gpt-6.2-sol")
	cand.FixedProviderType = domain.FixedProviderCodex
	cand.Protocol = domain.ProtocolOpenAIResponses
	card := domain.CredentialModelCatalog{CredentialID: "a", TokenVersion: 2, Source: "live", ValidUntil: now.Add(time.Minute).UnixMilli(), UltraFastModels: []string{"gpt-6.2-sol"}}
	for _, tc := range []struct {
		name         string
		change       func(*domain.CredentialModelCatalog)
		priced, want bool
	}{
		{"eligible", nil, true, true},
		{"ordinary account", func(c *domain.CredentialModelCatalog) { c.UltraFastModels = nil }, true, false},
		{"different model", func(c *domain.CredentialModelCatalog) { c.UltraFastModels = []string{"other"} }, true, false},
		{"stale", func(c *domain.CredentialModelCatalog) { c.Source = "stale" }, true, false},
		{"expired", func(c *domain.CredentialModelCatalog) { c.ValidUntil = now.Add(-time.Second).UnixMilli() }, true, false},
		{"missing price", nil, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := executeTestRequest(httptest.NewRecorder(), []*domain.RouteCandidate{cand})
			req.ServiceTier = domain.ServiceTierUltraFast
			req.ClientProtocol = domain.ProtocolOpenAIResponses
			req.CapabilityType = domain.CapabilityChat
			if tc.priced {
				req.BillingSnapshots = map[string]domain.BillingSnapshot{cand.Key(): {ServiceTier: req.ServiceTier}}
			}
			c := card
			if tc.change != nil {
				tc.change(&c)
			}
			s := &ExecuteStep{ClientRuntime: clientruntime.New(nil, nil), OAuthPool: &pinnableOAuthPool{}, CredentialModels: accountModelsStub{catalogs: map[string]domain.CredentialModelCatalog{"a": c}}}
			proofs, err := s.ultraFastCandidates(t.Context(), req)
			if (err == nil) != tc.want {
				t.Fatalf("admission error: %v", err)
			}
			if tc.want {
				p := proofs[cand.Key()]
				if !validUltraFastCredential(p, &domain.OAuthCredential{ID: "a", TokenVersion: 2}, now.UnixMilli()) || validUltraFastCredential(p, &domain.OAuthCredential{ID: "a", TokenVersion: 3}, now.UnixMilli()) || validUltraFastCredential(p, &domain.OAuthCredential{ID: "b", TokenVersion: 2}, now.UnixMilli()) {
					t.Fatal("selection was not bound to the observed credential revision")
				}
			}
		})
	}
}
