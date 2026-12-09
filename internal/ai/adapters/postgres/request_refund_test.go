package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/testsupport"
	"xiaodou/dai/internal/billing/ledger"
)

func TestRefundWithMissingOrStaleRequestRegistration(t *testing.T) {
	ctx := context.Background()
	pool, cleanup, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup(ctx)
	const tenant, user = "legacy-refund-tenant", "legacy-refund-user"
	seedDirectBillingAccounts(t, ctx, pool, tenant, user, "legacy-refund")
	grantTestBalance(t, ctx, pool, ledger.Ref{ID: tenant, Kind: ledger.KindTenant, TenantID: tenant}, 1000)
	grantTestBalance(t, ctx, pool, ledger.Ref{ID: user, Kind: ledger.KindUser, TenantID: tenant}, 1000)
	store := NewRequestStore(pool, fixedUsageBiller{result: domain.BillingResult{TenantPayableMicro: 100, UserChargedMicro: 200}}, nil)
	for _, tc := range []struct{ name, alter string }{
		{"missing", `DELETE FROM ai_request_keys WHERE request_id=$1`},
		{"stale", `UPDATE ai_request_keys SET registered_at=registered_at-interval '1 month' WHERE request_id=$1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := "legacy-refund-" + tc.name
			if err := store.Log(ctx, usageCompletionRequest(id, tenant, user)); err != nil {
				t.Fatal(err)
			}
			if _, err := store.DrainSettlements(ctx, 1); err != nil {
				t.Fatal(err)
			}
			mustExecUsageRepo(t, ctx, pool, tc.alter, id)
			start, results := make(chan struct{}), make(chan error, 2)
			for range 2 {
				go func() {
					<-start
					results <- store.Refund(ctx, id, "historical refund", "admin")
				}()
			}
			close(start)
			for range 2 {
				if err := <-results; err != nil {
					t.Error(err)
				}
			}
			if got := accountBalance(t, ctx, pool, tenant); got != 1000 {
				t.Fatalf("tenant balance = %d", got)
			}
			if got := accountBalance(t, ctx, pool, user); got != 1000 {
				t.Fatalf("user balance = %d", got)
			}
			var entries int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM bill_journal WHERE operation_id=$1`, "refund:"+id).Scan(&entries); err != nil || entries != 2 {
				t.Fatalf("refund journal entries = %d, error = %v", entries, err)
			}
		})
	}
	if err := store.Refund(ctx, "unknown-refund", "refund", "admin"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("unknown settlement error = %v", err)
	}
}
