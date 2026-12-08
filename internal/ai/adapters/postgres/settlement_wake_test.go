package postgres

import (
	"context"
	"testing"
	"time"

	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/testsupport"
	"xiaodou/dai/internal/billing/ledger"
)

func TestSettlementCommitWakeDrainsBacklogAndPollFindsRemoteWork(t *testing.T) {
	ctx := t.Context()
	pool, clean, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clean(context.Background()) })
	const tenant, user = "wake-tenant", "wake-user"
	seedDirectBillingAccounts(t, ctx, pool, tenant, user, "wake")
	grantTestBalance(t, ctx, pool, ledger.Ref{ID: tenant, TenantID: tenant, Kind: ledger.KindTenant}, 1000)
	store := NewRequestStore(pool, fixedUsageBiller{result: domain.BillingResult{TenantPayableMicro: 1}}, nil)
	remote := NewRequestStore(pool, store.biller, nil)
	add := func(s *RequestStore, id string) {
		t.Helper()
		if err := s.Log(ctx, usageCompletionRequest(id, tenant, user)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO bill_settlements(created_at,request_id,tenant_id,state,reason,tenant_due) SELECT now(),i::text,$1,'pending','fixture',1 FROM generate_series(1,100) i`, tenant); err != nil {
		t.Fatal(err)
	}
	work, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	poll := make(chan time.Time, 1)
	go func() { defer close(done); store.consumeSettlements(work, poll) }()
	t.Cleanup(func() { cancel(); <-done })
	await := func(n int) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for {
			var count int
			if err := pool.QueryRow(ctx, "SELECT count(*) FROM bill_settlements WHERE state='posted'").Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count == n {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("posted %d want %d", count, n)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	// No poll is available. One local commit must wake the worker and drain
	// more than one batch without another signal.
	add(store, "local")
	await(101)
	add(remote, "remote")
	poll <- time.Now()
	await(102)
	if got := accountBalance(t, ctx, pool, tenant); got != 898 {
		t.Fatalf("balance=%d", got)
	}
}
