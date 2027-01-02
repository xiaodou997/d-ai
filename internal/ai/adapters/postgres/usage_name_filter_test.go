package postgres

import (
	"context"
	"testing"
	dbgen "xiaodou/dai/internal/ai/db/gen"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/testsupport"
)

func TestUsageNameFiltersAreLiteralAcrossCountsStatsAndRows(t *testing.T) {
	ctx := t.Context()
	pool, cleanup, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cleanup(context.Background()) })
	for _, label := range []string{"a", "b", "c", "d"} {
		seedDirectBillingAccounts(t, ctx, pool, "tenant-0"+label, "user-"+label, label)
	}
	mustExecUsageRepo(t, ctx, pool, `UPDATE iam_tenants SET tenant_name='desk_'||tenant_id WHERE tenant_id='tenant-0a';
 UPDATE iam_tenants SET tenant_name='deskX'||tenant_id WHERE tenant_id='tenant-0b';
 UPDATE iam_accounts SET username='u_123',nickname='owner%one' WHERE user_id='user-a';
 UPDATE iam_accounts SET username='uX123',nickname='ownerXone' WHERE user_id='user-b';
 UPDATE iam_accounts SET username='u%123' WHERE user_id='user-c';
 UPDATE iam_accounts SET username='u\123' WHERE user_id='user-d';
 INSERT INTO bill_settlements(created_at,request_id,tenant_id,user_id,dimensions,state,reason,posted_at,tenant_due,user_due,tenant_charged,user_charged)
 SELECT now(), 'case-'||user_id,tenant_id,user_id,'{"model_code":"name-test"}','posted','reported_usage',now(),10,10,10,10
 FROM iam_accounts WHERE user_id IN ('user-a','user-b','user-c','user-d')`)
	repo := NewUsageRepo(dbgen.New(pool), pool)
	for _, tc := range []struct {
		tenantID, tenant, user string
		want                   int
	}{
		{"", "DESK_", "", 1},
		{"", "", "U_123", 1},
		{"", "", "u%123", 1},
		{"", "", `u\123`, 1},
		{"", "", "owner%", 1},
		{"tenant-0a", "", "u%123", 0},
		{"", "", "123", 4},
		{"", "", "", 4},
	} {
		f := domain.UsageFilter{TenantID: tc.tenantID, TenantName: tc.tenant, UserName: tc.user, ModelCode: "name-test"}
		n, err := repo.CountLogs(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		stats, err := repo.StatsFor(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := repo.ListLogs(ctx, f, 10, 0)
		if err != nil {
			t.Fatal(err)
		}
		if int(n) != tc.want || int(stats.TotalRequests) != tc.want || len(rows) != tc.want {
			t.Errorf("filter %+v: count=%d stats=%d rows=%d want %d", tc, n, stats.TotalRequests, len(rows), tc.want)
		}
	}
}
