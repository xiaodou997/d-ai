package postgres

import (
	"encoding/json"
	"math"
	"testing"

	"xiaodou/dai/internal/ai/domain"
)

func TestRegistrationSnapshotIsSentOnceAndWinningPriceSurvivesReplay(t *testing.T) {
	ctx := t.Context()
	pool, meter := snapshotPool(t, ctx)
	store := NewRequestStore(pool, nil, nil)
	req := usageCompletionRequest("priced-replay", "snapshot-tenant", "snapshot-user")
	prices := registrationPrices(32, req.Candidate.Key())
	req.BillingSnapshots = prices
	if err := store.Execute(ctx, req); err != nil {
		t.Fatal(err)
	}
	defer req.RecordLeaseStop()
	frozen, err := json.Marshal(prices)
	if err != nil {
		t.Fatal(err)
	}
	var same bool
	if err := pool.QueryRow(ctx, "SELECT facts->'pricing'=$2::jsonb FROM ai_requests WHERE request_id=$1", req.RequestID, frozen).Scan(&same); err != nil || !same {
		t.Fatalf("initial prices not durable: equal=%v err=%v", same, err)
	}
	for range 2 {
		if err := store.Log(ctx, req); err != nil {
			t.Fatal(err)
		}
	}
	replay := usageCompletionRequest(req.RequestID, "snapshot-tenant", "snapshot-user")
	replay.BillingSnapshots = prices
	if err := store.Log(ctx, replay); err != nil {
		t.Fatal(err)
	}
	if n := meter.sends.Load(); n != 1 {
		t.Fatalf("full price map submitted %d times", n)
	}
	winning, err := json.Marshal(prices[req.Candidate.Key()])
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT pricing->'snapshot'=$2::jsonb FROM bill_settlements WHERE request_id=$1", req.RequestID, winning).Scan(&same); err != nil || !same {
		t.Fatalf("winning price changed: equal=%v err=%v", same, err)
	}

	// Execution detail can be removed independently from the financial key.
	// Restore it on re-entry exactly as the original insert-on-conflict did.
	if _, err := pool.Exec(ctx, "DELETE FROM ai_requests WHERE request_id=$1", req.RequestID); err != nil {
		t.Fatal(err)
	}
	if err := store.Log(ctx, req); err != nil {
		t.Fatal(err)
	}
	if n := meter.sends.Load(); n != 2 {
		t.Fatalf("missing detail was not recreated: sends=%d", n)
	}
	if err := pool.QueryRow(ctx, "SELECT facts->'pricing'=$2::jsonb FROM ai_requests WHERE request_id=$1", req.RequestID, frozen).Scan(&same); err != nil || !same {
		t.Fatalf("restored detail differs: equal=%v err=%v", same, err)
	}
}

func TestRegistrationRollsBackKeyOnUnencodableInitialPrice(t *testing.T) {
	ctx := t.Context()
	pool, _ := snapshotPool(t, ctx)
	store := NewRequestStore(pool, nil, nil)
	req := usageCompletionRequest("invalid-price", "tenant", "user")
	req.BillingSnapshots = map[string]domain.BillingSnapshot{"bad": {EffectiveUserMultiplier: math.NaN()}}
	if err := store.Execute(ctx, req); err == nil {
		t.Fatal("invalid price accepted")
	}
	var exists bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM ai_request_keys WHERE request_id=$1)", req.RequestID).Scan(&exists); err != nil || exists {
		t.Fatalf("partial registration exists=%v err=%v", exists, err)
	}
}

func TestRegisteredSnapshotLookupHonorsOwnerAndCutover(t *testing.T) {
	ctx := t.Context()
	p, _ := snapshotPool(t, ctx)
	s := NewRequestStore(p, nil, nil)
	req := usageCompletionRequest("snapshot-guard", "tenant-a", "user-a")
	req.BillingSnapshots = registrationPrices(32, req.Candidate.Key())
	if err := s.Execute(ctx, req); err != nil {
		t.Fatal(err)
	}
	defer req.RecordLeaseStop()
	foreign := usageCompletionRequest(req.RequestID, "tenant-b", "user-b")
	foreign.BillingSnapshots = req.BillingSnapshots
	if err := s.Log(ctx, foreign); err == nil {
		t.Fatal("foreign registration accepted")
	}
	if _, err := p.Exec(ctx, "UPDATE bill_record_control SET closed_before=now()+interval '1 day' WHERE singleton"); err != nil {
		t.Fatal(err)
	}
	if err := s.Log(ctx, req); err == nil {
		t.Fatal("closed registration accepted")
	}
	var n int
	if err := p.QueryRow(ctx, "SELECT count(*) FROM bill_settlements WHERE request_id=$1", req.RequestID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("settlements=%d err=%v", n, err)
	}
}

func TestConcurrentFirstReportsPreserveOneSettlement(t *testing.T) {
	ctx := t.Context()
	p, _ := snapshotPool(t, ctx)
	s := NewRequestStore(p, fixedUsageBiller{result: domain.BillingResult{TenantPayableMicro: 90}}, nil)
	start := make(chan struct{})
	const n = 6
	done := make(chan error, n)
	for range n {
		go func() {
			req := usageCompletionRequest("shared-first", "tenant-a", "user-a")
			req.BillingSnapshots = registrationPrices(32, req.Candidate.Key())
			<-start
			done <- s.Log(ctx, req)
		}()
	}
	close(start)
	for range n {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	var rows, due int
	if err := p.QueryRow(ctx, "SELECT count(*),sum(tenant_due) FROM bill_settlements WHERE request_id='shared-first'").Scan(&rows, &due); err != nil || rows != 1 || due != 90 {
		t.Fatalf("rows=%d due=%d err=%v", rows, due, err)
	}
}

func TestSinglePriceReusesRegisteredEvidence(t *testing.T) {
	ctx := t.Context()
	p, meter := snapshotPool(t, ctx)
	s := NewRequestStore(p, nil, nil)
	req := usageCompletionRequest("single", "tenant", "user")
	req.BillingSnapshots = registrationPrices(1, req.Candidate.Key())
	if err := s.Execute(ctx, req); err != nil {
		t.Fatal(err)
	}
	defer req.RecordLeaseStop()
	for range 2 {
		if err := s.Log(ctx, req); err != nil {
			t.Fatal(err)
		}
	}
	if got := meter.commits.Load(); got != 3 {
		t.Fatalf("expected one commit each for registration, seal, and late delivery, got %d", got)
	}
	if got := meter.sends.Load(); got != 1 {
		t.Fatalf("single-candidate setup/seal/delivery should send the recovery snapshot only once, got %d", got)
	}
}

func TestFirstReportKeepsRecoveryRegistrationAfterSealFailure(t *testing.T) {
	ctx := t.Context()
	p, _ := snapshotPool(t, ctx)
	req := usageCompletionRequest("first-report-recovery", "tenant", "user")
	// Invalid breakdown JSON fails financial preparation after the registration
	// has committed. A retry can still use the same key and recovery evidence.
	store := NewRequestStore(p, fixedUsageBiller{result: domain.BillingResult{BillingBreakdownJSON: []byte("invalid")}}, nil)
	if err := store.Log(ctx, req); err == nil {
		t.Fatal("invalid breakdown accepted")
	}
	var recoverable bool
	err := p.QueryRow(ctx, `SELECT k.sealed_at IS NULL AND NOT EXISTS(SELECT 1 FROM bill_settlements WHERE request_id=k.request_id) FROM ai_request_keys k JOIN ai_requests r ON r.created_at=k.registered_at AND r.request_id=k.request_id WHERE k.request_id=$1`, req.RequestID).Scan(&recoverable)
	if err != nil || !recoverable {
		t.Fatalf("recovery registration: %v, %v", recoverable, err)
	}
	if err := NewRequestStore(p, nil, nil).Log(ctx, req); err != nil {
		t.Fatal(err)
	}
}
