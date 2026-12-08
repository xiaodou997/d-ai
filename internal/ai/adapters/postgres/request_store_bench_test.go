package postgres

import (
	"context"
	"strconv"
	"testing"

	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/testsupport"
	"xiaodou/dai/internal/billing/ledger"
)

// Measures durable completions including final delivery and posting. The fixed
// biller excludes route planning and upstream IO. Each run owns a fresh schema.
func BenchmarkRequestSettlement(b *testing.B) {
	ctx := b.Context()
	pool, clean, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 4})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := clean(context.Background()); err != nil {
			b.Error(err)
		}
	})
	const tenant, user = "bench-tenant", "bench-user"
	seedDirectBillingAccounts(b, ctx, pool, tenant, user, "bench")
	const initial = 100_000_000_000
	for _, ref := range []ledger.Ref{{ID: tenant, TenantID: tenant, Kind: ledger.KindTenant}, {ID: user, TenantID: tenant, Kind: ledger.KindUser}} {
		grantTestBalance(b, ctx, pool, ref, initial)
	}
	_, err = pool.Exec(ctx, `INSERT INTO bill_settlements(created_at,request_id,tenant_id,state,reason,posted_at)
SELECT now(),i::text,'history',CASE WHEN i%2=0 THEN 'posted' ELSE 'waived' END,'fixture',CASE WHEN i%2=0 THEN now() END FROM generate_series(1,100000) i;
ANALYZE bill_settlements`)
	if err != nil {
		b.Fatal(err)
	}
	store := NewRequestStore(pool, fixedUsageBiller{result: domain.BillingResult{TenantPayableMicro: 10, UserChargedMicro: 20}}, nil)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := usageCompletionRequest("bench-"+strconv.Itoa(i), tenant, user)
		if err := store.Execute(ctx, req); err != nil {
			b.Fatal(err)
		}
		if err := store.Log(ctx, req); err != nil {
			b.Fatal(err)
		}
		if err := store.Log(ctx, req); err != nil {
			b.Fatal(err)
		}
		if (i+1)%50 == 0 || i+1 == b.N {
			if _, err := store.DrainSettlements(ctx, 50); err != nil {
				b.Fatal(err)
			}
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "posted/s")
	if want, got := int64(initial)-int64(b.N)*20, accountBalance(b, ctx, pool, user); got != want {
		b.Fatalf("user balance %d, want %d", got, want)
	}
	if want, got := int64(initial)-int64(b.N)*10, accountBalance(b, ctx, pool, tenant); got != want {
		b.Fatalf("tenant balance %d, want %d", got, want)
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM bill_settlements WHERE tenant_id=$1 AND state='posted'", tenant).Scan(&n); err != nil || n != b.N {
		b.Fatalf("posted=%d want=%d err=%v", n, b.N, err)
	}
}
