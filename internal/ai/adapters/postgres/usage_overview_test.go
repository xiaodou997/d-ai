package postgres

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/testsupport"
)

func TestUsageOverviewUsesAllRowsAndLocalDayBoundaries(t *testing.T) {
	pool, cleanup, err := testsupport.OpenAsyncTaskTestPool(t.Context(), testsupport.AsyncTaskPoolOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cleanup(context.Background()) })
	ctx := t.Context()
	local, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(local)
	end := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, local)
	mid := end.AddDate(0, 0, -1)
	start := end.AddDate(0, 0, -7)
	seedDirectBillingAccounts(t, ctx, pool, "overview-tenant", "overview-user", "overview")
	_, err = pool.Exec(ctx, `
 INSERT INTO bill_settlements(created_at,request_id,tenant_id,user_id,dimensions,evidence,reason,state,
  tenant_due,tenant_charged,user_due,user_charged,posted_at,refunded_at)
 SELECT CASE WHEN n=1 THEN $1::timestamptz WHEN n=2 THEN $2::timestamptz-interval '1 microsecond'
   WHEN n=121 THEN $3::timestamptz ELSE $2::timestamptz END,
 'case-'||n,CASE WHEN n=122 THEN 'another' ELSE 'overview-tenant' END,
 CASE WHEN n=123 THEN 'other-user' ELSE 'overview-user' END,
 jsonb_build_object('model_code','m-'||(n%11),'request_source',CASE WHEN n=124 THEN 'api_key' ELSE 'web_chat' END,'request_total_ms',150),
 '{"usage":{"protocol":"anthropic_messages","reported_fields":{"input_tokens":10,"output_tokens":3,"cache_read_tokens":4}}}',
 'reported_usage',CASE WHEN n=2 THEN 'refunded' ELSE 'posted' END,50,50,100,100,now(),CASE WHEN n=2 THEN now() END
 FROM generate_series(1,124) n`, start, mid, end)
	if err != nil {
		t.Fatal(err)
	}
	store := NewRequestStore(pool, nil, nil)
	q := domain.UsageOverviewQuery{RecordScope: domain.RecordScope{TenantID: "overview-tenant", UserID: "overview-user", EndUser: true}, From: start, To: end, TimeZone: "Asia/Shanghai", Source: "web_chat"}
	report, err := store.UsageOverview(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if report.Total.Requests != 120 || report.Total.UserCharged != 12000 || report.Total.UserRefunded != 100 ||
		report.Total.InputTokens != 1200 || report.Total.OutputTokens != 360 || report.Total.TotalTokens != 2040 ||
		report.Total.TokenSamples != 120 || report.Total.AvgTotalMs == nil || *report.Total.AvgTotalMs != 150 ||
		len(report.Models) != 8 || len(report.Users) != 0 || len(report.Sources) != 0 {
		t.Fatalf("scope or aggregation: %+v", report)
	}
	if len(report.Days) != 3 || report.Days[0].Key != start.Format(time.DateOnly) || report.Days[1].Key != mid.AddDate(0, 0, -1).Format(time.DateOnly) ||
		report.Days[2].Key != mid.Format(time.DateOnly) || report.Days[2].Requests != 118 {
		t.Fatalf("midnight: %+v", report.Days)
	}
	raw, err := json.Marshal(report)
	if err != nil || strings.Contains(string(raw), "tenant_net") || strings.Contains(string(raw), "other-user") {
		t.Fatalf("cross-scope exposure: %s %v", raw, err)
	}
	summary, err := store.RecordSummary(ctx, domain.RecordQuery{RecordScope: q.RecordScope, From: &start, To: &end, Source: q.Source})
	if err != nil || summary.UserCharged != report.Total.UserCharged || summary.UserRefunded != report.Total.UserRefunded ||
		summary.TotalTokens != report.Total.TotalTokens || summary.Requests != report.Total.Requests {
		t.Fatalf("summary differs: %+v %v", summary, err)
	}
	q.Source = ""
	q.UserID = ""
	q.EndUser = false
	tenant, err := store.UsageOverview(ctx, q)
	if err != nil || tenant.Total.Requests != 122 || tenant.Total.TenantNet == nil || *tenant.Total.TenantNet != 6050 ||
		len(tenant.Sources) != 2 || len(tenant.Users) != 2 || tenant.Users[0].Key != "overview-user" || tenant.Users[0].UserName == "" ||
		len(tenant.Days) != 0 {
		t.Fatalf("tenant: %+v %v", tenant, err)
	}
	q.Source = "unknown"
	empty, err := store.UsageOverview(ctx, q)
	if err != nil || empty.Total.Requests != 0 || empty.Total.LastActive != nil || len(empty.Models) > 0 {
		t.Fatalf("empty: %+v %v", empty, err)
	}
	q.EndUser = true
	if _, err = store.UsageOverview(ctx, q); err == nil {
		t.Fatal("unscoped customer accepted")
	}
}
