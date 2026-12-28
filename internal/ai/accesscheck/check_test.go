package accesscheck

import (
	"context"
	"errors"
	"testing"
	"time"

	"xiaodou/dai/internal/ai/commercial"
	"xiaodou/dai/internal/ai/core/identity"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/routing"
	"xiaodou/dai/internal/ai/serving"
	"xiaodou/dai/internal/ai/subscription"
)

type checks struct {
	account                    Account
	balances                   serving.AccountBalances
	decision                   subscription.GateDecision
	pending, blocked, paused   bool
	planErr, priceErr, lineErr error
	groups                     []commercial.AccessibleGroup
	source                     string
	plans, routes              int
}

func (c *checks) Account(context.Context, string, string) (Account, error) { return c.account, nil }
func (c *checks) BillingOpen(context.Context) (bool, error)                { return !c.paused, nil }
func (c *checks) Models(_ context.Context, _ []string, kind domain.CapabilityType) (map[string]map[string]domain.UpstreamProtocol, error) {
	p := domain.ProtocolOpenAIChat
	if kind == domain.CapabilityImage {
		p = domain.ProtocolOpenAIImages
	}
	return map[string]map[string]domain.UpstreamProtocol{"g": {"model": p}}, nil
}
func (c *checks) IsBanned(context.Context, string) (bool, error)       { return c.blocked, nil }
func (c *checks) IsTenantBanned(context.Context, string) (bool, error) { return false, nil }
func (c *checks) ResolveAccessibleGroups(context.Context, identity.Subject) ([]commercial.AccessibleGroup, error) {
	return c.groups, nil
}
func (c *checks) ResolveBalances(context.Context, string, string) (serving.AccountBalances, error) {
	return c.balances, nil
}
func (c *checks) PreviewGate(context.Context, string, string) (subscription.GateDecision, bool, error) {
	c.plans++
	return c.decision, c.pending, c.planErr
}
func (c *checks) SelectCandidates(_ context.Context, req *serving.Request) ([]*domain.RouteCandidate, error) {
	c.routes++
	c.source = req.BillingSource
	return []*domain.RouteCandidate{{RouteID: "r", GroupID: req.Subject.GroupID, ModelCode: req.RequestedModel}}, nil
}
func (c *checks) PrepareBilling(context.Context, *serving.Request, *domain.RouteCandidate) (domain.BillingSnapshot, error) {
	return domain.BillingSnapshot{}, c.priceErr
}
func (c *checks) Inspect(context.Context, []*domain.RouteCandidate) (bool, error) {
	return true, c.lineErr
}
func TestAccessCheckDistinguishesFundingAndAuthorization(t *testing.T) {
	for _, tc := range []struct {
		name       string
		change     func(*checks)
		key, state string
	}{
		{"covered", func(*checks) {}, "user_balance", "ok"},
		{"debt", func(c *checks) { c.balances.UserMicroUSD = -1 }, "user_balance", "action"},
		{"tenant", func(c *checks) { c.balances.TenantMicroUSD = 0 }, "tenant_balance", "action"},
		{"outside", func(c *checks) { c.decision.GroupQuotaDebitMultipliers = map[string]float64{"other": 1} }, "user_balance", "action"},
		{"exhausted", func(c *checks) { c.decision.Covered = false }, "user_balance", "action"},
		{"image", func(*checks) {}, "user_balance", "action"},
		{"unopened", func(c *checks) { c.groups = nil }, "groups", "action"},
		{"disabled", func(c *checks) { c.account.TenantStatus = "suspended" }, "tenant", "action"},
		{"pending", func(c *checks) { c.pending = true }, "user_balance", "unknown"},
		{"subscription error", func(c *checks) { c.planErr = errors.New("unavailable") }, "plan", "unknown"},
		{"banned", func(c *checks) { c.blocked = true }, "account", "action"},
		{"activation", func(c *checks) { c.account.CredentialState = "pending_activation" }, "activation", "action"},
		{"paused", func(c *checks) { c.paused = true }, "billing", "action"},
		{"price missing", func(c *checks) { c.priceErr = domain.ErrNotFound }, "price", "action"},
		{"pricing error", func(c *checks) { c.priceErr = errors.New("private") }, "price", "unknown"},
		{"line error", func(c *checks) { c.lineErr = errUnknown }, "line", "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &checks{account: Account{"active", "active", "active"}, balances: serving.AccountBalances{TenantMicroUSD: 10, UserPresent: true},
				decision: subscription.GateDecision{Covered: true, SubscriptionID: "s", GroupQuotaDebitMultipliers: map[string]float64{"g": 1}},
				groups:   []commercial.AccessibleGroup{{Group: commercial.Group{ID: "g", Name: "standard"}}}}
			tc.change(c)
			service := Service{Directory: c, Bans: c, Groups: c, Balances: c, Plans: c, Selector: c, Pricing: c, Lines: c}
			q := Query{TenantID: "tenant", UserID: "user", Kind: "chat"}
			if tc.name == "image" {
				q.Kind = "image"
			}
			report, err := service.Check(t.Context(), q)
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "covered" && c.source != "subscription" || tc.name == "image" && (c.source != "payg" || c.plans != 0) || tc.name == "unopened" && c.routes != 0 {
				t.Fatalf("unexpected billing or route decision %+v", c)
			}
			for _, i := range report.Checks {
				if i.Key == tc.key && i.State == tc.state {
					return
				}
			}
			t.Fatal(report.Checks)
		})
	}
}

type snapshots struct {
	phase    routing.AvailabilityPhase
	quota    bool
	excluded bool
}

func (s snapshots) Read(_ context.Context, scopes []routing.FaultScope) (map[string]routing.AvailabilitySnapshot, error) {
	out := map[string]routing.AvailabilitySnapshot{}
	for _, scope := range scopes {
		out[scope.Key] = routing.AvailabilitySnapshot{Phase: s.phase}
	}
	return out, nil
}
func (s snapshots) ListModelCredentials(context.Context, string) ([]domain.CredentialModelIdentity, error) {
	return []domain.CredentialModelIdentity{{ID: "c", PoolID: "pool"}}, nil
}
func (s snapshots) ReadCredentialQuotas(context.Context, []string) (map[string][]domain.CredentialQuota, error) {
	var zero float64
	if !s.quota {
		return nil, nil
	}
	return map[string][]domain.CredentialQuota{"c": {{Model: "model", Windows: []domain.CredentialQuotaWindow{{Remaining: &zero, ResetAt: time.Now().Add(time.Hour).UnixMilli()}}}}}, nil
}
func (s snapshots) CachedCredentialModels(domain.CredentialModelIdentity) domain.CredentialModelCatalog {
	if s.excluded {
		return domain.CredentialModelCatalog{Source: "cache", Models: []string{"other"}, ValidUntil: time.Now().Add(time.Hour).UnixMilli()}
	}
	return domain.CredentialModelCatalog{}
}
func TestAccessCheckPoolAvailability(t *testing.T) {
	for _, tc := range []struct {
		state          snapshots
		ready, unknown bool
	}{
		{snapshots{phase: routing.Available}, true, false},
		{snapshots{phase: routing.Available, quota: true}, false, false},
		{snapshots{phase: routing.Available, excluded: true}, false, false},
		{snapshots{phase: routing.Cooling}, false, false},
		{snapshots{phase: routing.Recovering}, false, true},
	} {
		lines := Lines{Availability: tc.state, Pool: tc.state, Catalog: tc.state}
		ok, err := lines.Inspect(t.Context(), []*domain.RouteCandidate{{PoolID: "pool", ModelCode: "public", PoolUpstreamModel: "model"}})
		if ok != tc.ready || (err != nil) != tc.unknown {
			t.Fatalf("state %+v got %v %v", tc, ok, err)
		}
	}
}
