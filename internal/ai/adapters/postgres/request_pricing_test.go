package postgres

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	coreidentity "xiaodou/dai/internal/ai/core/identity"
	dbgen "xiaodou/dai/internal/ai/db/gen"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/serving"
)

func TestBillingGuardSharesOnlyIdenticalReadsWithinRequest(t *testing.T) {
	const g = "22222222-2222-2222-2222-222222222222"
	prices := map[priceLookup]int{}
	groups := map[dbgen.GetUserGroupParams]int{}
	r := pricingReads{price: func(_ context.Context, k priceLookup) (domain.PriceBookEntry, error) {
		prices[k]++
		e := chatEntry()
		e.PriceBookID = k.book
		return e, nil
	},
		group: func(_ context.Context, k dbgen.GetUserGroupParams) (dbgen.AiUserGroup, error) {
			groups[k]++
			return dbgen.AiUserGroup{}, pgx.ErrNoRows
		}}
	guard := serving.BillingGuardStep{Resolver: r}
	for round := 1; round <= 2; round++ {
		a := domain.RouteCandidate{CandidateID: "a", GroupID: g, GroupDefaultUserMultiplier: 1, ModelCode: "m", CapabilityType: domain.CapabilityChat, RetailPriceBookID: "sell", AccountPriceBookID: "a"}
		b := a
		b.CandidateID = "b"
		b.AccountPriceBookID = "b"
		b.GroupDefaultUserMultiplier = 2
		req := &serving.Request{Subject: &coreidentity.Subject{Scope: coreidentity.ScopeUser, TenantID: "tenant", UserID: "user"}, Candidates: []*domain.RouteCandidate{&a, &b}}
		if err := guard.Execute(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		if len(prices) != 3 || len(groups) != 1 || len(req.BillingSnapshots) != 2 {
			t.Fatal(prices, groups, req.BillingSnapshots)
		}
		for _, n := range prices {
			if n != round {
				t.Fatal(prices)
			}
		}
		for _, n := range groups {
			if n != round {
				t.Fatal(groups)
			}
		}
		for _, c := range req.Candidates {
			s := req.BillingSnapshots[c.Key()]
			if s.EffectiveUserMultiplier != c.GroupDefaultUserMultiplier || s.AccountEntry.PriceBookID != c.AccountPriceBookID {
				t.Fatal(s)
			}
		}
	}
}
