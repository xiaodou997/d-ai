package postgres

import (
	"context"
	"testing"

	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/testsupport"
	"xiaodou/dai/internal/billing/ledger"
)

func TestSealedCashObligationsReconcileAcrossDelayedPosting(t *testing.T) {
	ctx := t.Context()
	pool, cleanup, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 3})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cleanup(context.Background()) })
	const tenant, user = "lag-tenant", "lag-user"
	seedDirectBillingAccounts(t, ctx, pool, tenant, user, "delayed")
	for _, r := range []ledger.Ref{{ID: tenant, TenantID: tenant, Kind: ledger.KindTenant}, {ID: user, TenantID: tenant, Kind: ledger.KindUser}} {
		grantTestBalance(t, ctx, pool, r, 10000)
	}
	store := NewRequestStore(pool, fixedUsageBiller{result: domain.BillingResult{TenantPayableMicro: 100, UserChargedMicro: 250}}, nil)
	for _, id := range []string{"lag-a", "lag-b"} {
		req := usageCompletionRequest(id, tenant, user)
		if err := store.Log(ctx, req); err != nil {
			t.Fatal(err)
		}
		if err := store.Log(ctx, req); err != nil {
			t.Fatal(err)
		}
	}
	for posted := 0; posted <= 2; posted++ {
		var tenantDue, userDue, n int64
		if err := pool.QueryRow(ctx, `SELECT COALESCE(sum(tenant_due),0),COALESCE(sum(user_due),0),count(*) FROM bill_settlements WHERE state IN ('pending','review') AND tenant_id=$1`, tenant).Scan(&tenantDue, &userDue, &n); err != nil {
			t.Fatal(err)
		}
		if n != int64(2-posted) || tenantDue != 100*n || userDue != 250*n {
			t.Fatalf("posted=%d, open items=%d tenant due=%d user due=%d", posted, n, tenantDue, userDue)
		}
		if accountBalance(t, ctx, pool, tenant)-tenantDue != 9800 || accountBalance(t, ctx, pool, user)-userDue != 9500 {
			t.Fatal("posted balance less sealed cash due changed during drain")
		}
		if posted < 2 {
			if n, err := store.DrainSettlements(ctx, 1); err != nil || n != 1 {
				t.Fatalf("drain: n=%d err=%v", n, err)
			}
		}
	}
}
