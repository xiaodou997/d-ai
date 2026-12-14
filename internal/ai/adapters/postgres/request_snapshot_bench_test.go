package postgres

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/testsupport"
)

// Count only the full map of candidate prices bound to the request detail
// insert. The winning price stored in financial evidence is a separate write.
type registrationPayloads struct{ sends, bytes, commits atomic.Int64 }

func (p *registrationPayloads) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if strings.EqualFold(q.SQL, "commit") {
		p.commits.Add(1)
	}
	if strings.Contains(q.SQL, "INSERT INTO ai_requests(") && len(q.Args) == 8 {
		if raw, ok := q.Args[7].([]byte); ok {
			p.sends.Add(1)
			p.bytes.Add(int64(len(raw)))
		}
	}
	return ctx
}
func (*registrationPayloads) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func snapshotPool(t testing.TB, ctx context.Context) (*pgxpool.Pool, *registrationPayloads) {
	t.Helper()
	base, clean, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 3})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := clean(context.Background()); err != nil {
			t.Error(err)
		}
	})
	meter := &registrationPayloads{}
	cfg := base.Config()
	cfg.ConnConfig.Tracer = meter
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool, meter
}

func registrationPrices(n int, winning string) map[string]domain.BillingSnapshot {
	m := make(map[string]domain.BillingSnapshot, n)
	entry := chatEntry()
	entry.ModelCode = "priced-chat"
	entry.CapabilityType = "chat"
	entry.PriceBookID = "55555555-5555-4555-8555-555555555555"
	for i := 0; i < n; i++ {
		key := fmt.Sprintf("candidate-%04d", i)
		if i == 0 {
			key = winning
		}
		m[key] = domain.BillingSnapshot{RetailEntry: entry, AccountEntry: entry, GroupName: "fixture", EffectiveUserMultiplier: 1, ServiceTier: domain.ServiceTierStandard}
	}
	return m
}

// Serial register, financial seal and late delivery. Funds are waived here so
// background posting cannot obscure the cost of registration. Check the rows
// after timing; BenchmarkRequestSettlement covers actual balance mutations.
func BenchmarkRequestSnapshotDelivery(b *testing.B) {
	for _, n := range []int{1, 32, 128} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			ctx := b.Context()
			pool, meter := snapshotPool(b, ctx)
			store := NewRequestStore(pool, nil, nil)
			base := usageCompletionRequest("", "bench-tenant", "bench-user")
			prices := registrationPrices(n, base.Candidate.Key())
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				req := usageCompletionRequest(fmt.Sprint(i), "bench-tenant", "bench-user")
				i++
				req.BillingSnapshots = prices
				if err := store.Execute(ctx, req); err != nil {
					b.Fatal(err)
				}
				if err := store.Log(ctx, req); err != nil {
					b.Fatal(err)
				}
				if err := store.Log(ctx, req); err != nil {
					b.Fatal(err)
				}
			}
			var rows int
			if err := pool.QueryRow(ctx, "SELECT count(*) FROM bill_settlements WHERE state='waived' AND pricing->'snapshot'->'RetailEntry' IS NOT NULL").Scan(&rows); err != nil || rows != i {
				b.Fatalf("sealed=%d want=%d err=%v", rows, i, err)
			}
			b.ReportMetric(float64(meter.sends.Load())/float64(i), "snapshot-sends/op")
			b.ReportMetric(float64(meter.bytes.Load())/float64(i), "snapshot-B/op")
		})
	}
}
