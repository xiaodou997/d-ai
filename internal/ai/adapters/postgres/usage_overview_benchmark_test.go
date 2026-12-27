package postgres

import (
	"context"
	"testing"
	"time"

	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/testsupport"
)

// Run explicitly with -bench '^BenchmarkUsageOverview$'. Setup, insertion and
// ANALYZE are outside the timer. The timed path includes SQL, ranking and Go scans.
func BenchmarkUsageOverview(b *testing.B) {
	ctx := b.Context()
	pool, cleanup, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 2})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = cleanup(context.Background()) })
	end := time.Now().UTC().Truncate(time.Second)
	start := end.AddDate(0, 0, -90)
	if _, err = pool.Exec(ctx, `SELECT ensure_request_record_partitions($1::timestamptz)`, start); err != nil {
		b.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `
    INSERT INTO bill_settlements (created_at, request_id, tenant_id, user_id, dimensions, evidence, reason, state,
        tenant_due, tenant_charged, user_due, user_charged, posted_at, refunded_at)
    SELECT $1::timestamptz - interval '90 days' * n / 50000.0, 'bench-'||n, 'tenant',
           CASE WHEN n%10=0 THEN 'primary' ELSE 'u-'||(n%997) END,
           jsonb_build_object('model_code','model-'||(n%23),'request_source',
              (array['api_key','web_chat','web_image','web_video'])[n%4+1],'request_total_ms',n%2000+1),
           '{"usage":{"protocol":"openai_chat","reported_fields":{"input_tokens":1000,"output_tokens":100}}}',
           'reported_usage', CASE WHEN n%100=0 THEN 'refunded' ELSE 'posted' END,
           50,50,100,100,now(),CASE WHEN n%100=0 THEN now() END
    FROM generate_series(1,50000) n`, end); err != nil {
		b.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `ANALYZE bill_settlements`); err != nil {
		b.Fatal(err)
	}
	store := NewRequestStore(pool, nil, nil)
	for _, tc := range []struct {
		name, user string
		days       int
		want       int64
	}{
		{"tenant_90d", "", 90, 50000},
		{"customer_7d", "primary", 7, 388},
	} {
		b.Run(tc.name, func(b *testing.B) {
			q := domain.UsageOverviewQuery{RecordScope: domain.RecordScope{TenantID: "tenant", UserID: tc.user, EndUser: tc.user != ""}, From: end.AddDate(0, 0, -tc.days), To: end, TimeZone: "Asia/Shanghai"}
			b.ReportAllocs()
			for b.Loop() {
				report, err := store.UsageOverview(b.Context(), q)
				if err != nil {
					b.Fatal(err)
				}
				if report.Total.Requests != tc.want || report.Total.TotalTokens != tc.want*1100 || len(report.Models) != 8 {
					b.Fatalf("unexpected aggregate: total=%+v models=%d", report.Total, len(report.Models))
				}
			}
			b.ReportMetric(float64(tc.want), "matched_rows/op")
		})
	}
}
