package postgres

import (
	"context"
	"testing"
	"time"

	dbgen "xiaodou/dai/internal/ai/db/gen"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/testsupport"
)

func TestDashboardRefundsStayInOriginalRequestWindowAndScope(t *testing.T) {
	ctx := t.Context()
	pool, cleanup, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cleanup(context.Background()) })
	now := time.Now().UTC()
	end := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	start := end.Add(-24 * time.Hour)
	if _, err = pool.Exec(ctx, `SELECT ensure_request_record_partitions($1)`, start); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
 INSERT INTO bill_settlements(created_at, request_id, tenant_id, user_id, dimensions,
  state,reason,posted_at,refunded_at,tenant_due,user_due,tenant_charged,user_charged)
 SELECT $1::timestamptz, id, tenant, 'u',
 jsonb_build_object('model_code',model,'upstream_account_id','33333333-3333-3333-3333-333333333333'),
 CASE WHEN refund THEN 'refunded' ELSE 'posted' END,'reported_usage',$1,CASE WHEN refund THEN $2::timestamptz END,
 price,price*2,price,price*2
 FROM (VALUES ('charged','org','m',false,150), ('reversed','org','m',true,300),
 ('other-model','org','elsewhere',false,1000),('other-tenant','other','m',true,1500))
 AS fixtures(id,tenant,model,refund,price)`, start, now)
	if err != nil {
		t.Fatal(err)
	}
	q := dbgen.New(pool)
	dashboard, usage := NewDashboardRepo(q), NewUsageRepo(q, pool)
	scope := domain.DashboardFilter{TenantID: "org", ModelCode: "m", DateFrom: &start, DateTo: &end}
	f := domain.UsageSummaryFilter{TenantID: scope.TenantID, ModelCode: scope.ModelCode, DateFrom: &start, DateTo: &end}
	h, err := dashboard.Summary(ctx, scope)
	if err != nil || h.TotalRequests != 2 || h.TotalTenantPayableMicro != 450 || h.TotalUserChargedMicro != 900 ||
		h.NetTenantMicro() != 150 || h.NetUserMicro() != 300 {
		t.Fatalf("dashboard: %+v %v", h, err)
	}
	trend, err := usage.DailyTrend(ctx, scope)
	if err != nil || len(trend) != 1 || trend[0].TenantPayableMicro != 450 || trend[0].TenantRefundedMicro != 300 ||
		trend[0].UserRefundedMicro != 600 || trend[0].RequestCount != 2 {
		t.Fatalf("trend: %+v %v", trend, err)
	}
	byModel, err := usage.Summary(ctx, f)
	if err != nil || len(byModel) != 1 || byModel[0].TenantRefundedMicro != 300 || byModel[0].UserRefundedMicro != 600 {
		t.Fatalf("models: %+v %v", byModel, err)
	}
	models, err := dashboard.TopModels(ctx, scope, 10)
	if err != nil || len(models) != 1 || models[0].TenantRefundedMicro != 300 {
		t.Fatalf("model ranking: %+v %v", models, err)
	}
	tenants, err := dashboard.TopTenants(ctx, scope, 10)
	if err != nil || len(tenants) != 1 || tenants[0].TenantRefundedMicro != 300 {
		t.Fatalf("tenant ranking: %+v %v", tenants, err)
	}
	users, err := usage.UserRanking(ctx, f, 10)
	if err != nil || len(users) != 1 || users[0].UserRefundedMicro != 600 {
		t.Fatalf("user ranking: %+v %v", users, err)
	}
	accounts, err := usage.UpstreamSummary(ctx, f)
	if err != nil || len(accounts) != 1 || accounts[0].TenantRefundedMicro != 300 {
		t.Fatalf("upstream: %+v %v", accounts, err)
	}
	next, err := dashboard.Summary(ctx, domain.DashboardFilter{TenantID: "org", DateFrom: &end})
	if err != nil || next.TotalRequests != 0 || next.TenantRefundedMicro != 0 {
		t.Fatalf("refund applied again to new month: %+v %v", next, err)
	}
}
