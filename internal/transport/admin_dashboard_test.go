package transport

import (
	"context"
	"errors"
	"testing"

	systemports "xiaodou/dai/internal/system/ports"
)

type settlementDashboardStub struct {
	systemports.AdminDashboardReader
	health systemports.SettlementHealth
	err    error
}

func (s settlementDashboardStub) SettlementHealth(context.Context) (systemports.SettlementHealth, error) {
	return s.health, s.err
}

func TestDashboardAlertsExposeBlockersWithoutReportingPendingAsFailed(t *testing.T) {
	h := &adminHandlers{systemRepo: settlementDashboardStub{health: systemports.SettlementHealth{
		PendingCount: 2, OverdueCount: 1, ReviewCount: 1,
		Blockers: []systemports.SettlementBlocker{
			{RequestID: "slow", Status: "pending", CreatedTime: 1},
			{RequestID: "review", Status: "review", CreatedTime: 2},
		},
	}}}
	result, err := h.dashboardAlerts(t.Context(), &struct{}{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Body.Settlement.AdmissionOpen || len(result.Body.Settlement.Blockers) != 2 || len(result.Body.FailedTransactions) != 1 ||
		result.Body.FailedTransactions[0].RequestID != "review" || result.Body.FailedTransactions[0].CreatedTime != 2 {
		t.Fatalf("unexpected snapshot: %+v", result.Body)
	}
	h.systemRepo = settlementDashboardStub{err: errors.New("unavailable")}
	if result, err := h.dashboardAlerts(t.Context(), &struct{}{}); err == nil || result != nil {
		t.Fatal("hidden alert read failure")
	}
}
