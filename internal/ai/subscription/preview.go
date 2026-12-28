package subscription

import (
	"context"
	"time"
)

// PreviewGate reads the same limits as ResolveForGate without advancing the
// subscription queue. A pending activation needs the real admission transaction.
func (s *Service) PreviewGate(ctx context.Context, tenantID, userID string) (GateDecision, bool, error) {
	live, err := s.repo.GetLiveSubs(ctx, tenantID, userID)
	if err != nil {
		return GateDecision{}, false, err
	}
	active, pending := classifyLiveSubscriptions(live)
	now := time.Now()
	if active == nil || active.ExpiresAt != nil && !active.ExpiresAt.After(now) {
		return GateDecision{}, pending != nil, nil
	}
	return GateDecision{SubscriptionID: active.ID, Covered: s.hasRemaining(active, now), GroupQuotaDebitMultipliers: active.GroupQuotaDebitMultipliers}, false, nil
}
