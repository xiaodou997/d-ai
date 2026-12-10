package postgres

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"xiaodou/dai/internal/ai/apikey"
	coreidentity "xiaodou/dai/internal/ai/core/identity"
	dbgen "xiaodou/dai/internal/ai/db/gen"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/gateway"
	"xiaodou/dai/internal/ai/serving"
	"xiaodou/dai/internal/ai/testsupport"
	"xiaodou/dai/internal/billing/ledger"
)

type meterFixture struct {
	pool                    *pgxpool.Pool
	store                   *RequestStore
	group, key, rawKey, sub string
}

const meterTenant, meterUser = "meter-tenant", "meter-user"
const meterOpening int64 = 1_000_000_000

func newMeterFixture(t testing.TB, ctx context.Context, subscription bool) meterFixture {
	t.Helper()
	p, cleanup, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if e := cleanup(context.Background()); e != nil {
			t.Error(e)
		}
	})
	seedDirectBillingAccounts(t, ctx, p, meterTenant, meterUser, "meter")
	for _, r := range []ledger.Ref{{ID: meterTenant, TenantID: meterTenant, Kind: ledger.KindTenant}, {ID: meterUser, TenantID: meterTenant, Kind: ledger.KindUser}} {
		grantTestBalance(t, ctx, p, r, meterOpening)
	}
	f := meterFixture{pool: p, group: uuid.NewString(), key: uuid.NewString(), rawKey: apikey.Prefix + uuid.NewString()}
	if _, err = p.Exec(ctx, "INSERT INTO ai_groups(id,tenant_id,name,retail_price_book_id) VALUES($1,$2,'meter',gen_random_uuid())", f.group, meterTenant); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Exec(ctx, `INSERT INTO ai_api_keys(id,tenant_id,user_id,group_id,owner_type,key_hash,key_ciphertext,name)
VALUES($1,$2,$3,$4,'user',$5,'test','meter')`, f.key, meterTenant, meterUser, f.group, apikey.Hash(f.rawKey)); err != nil {
		t.Fatal(err)
	}
	if subscription {
		f.sub = uuid.NewString()
		if _, err = p.Exec(ctx, `INSERT INTO ai_sub_subscriptions(id,tenant_id,user_id,plan_id,order_id,plan_name_snapshot,duration_days,total_limit_micro,window_5h_limit_micro,window_7d_limit_micro)
VALUES($1,$2,$3,gen_random_uuid(),gen_random_uuid(),'meter',30,1000000000,1000000000,1000000000)`, f.sub, meterTenant, meterUser); err != nil {
			t.Fatal(err)
		}
	}
	f.store = NewRequestStore(p, fixedUsageBiller{result: domain.BillingResult{TenantPayableMicro: 10, UserChargedMicro: 20, APIKeyQuotaCostMicro: 5, RetailBaseMicro: 20}}, nil)
	return f
}
func (f meterFixture) request(id string) *serving.Request {
	req := usageCompletionRequest(id, meterTenant, meterUser)
	req.Subject.APIKeyID = f.key
	req.Subject.AuthMethod = coreidentity.AuthMethodAPIKey
	req.Subject.RequestSource = coreidentity.RequestSourceAPIKey
	if f.sub != "" {
		req.BillingSource = "subscription"
		req.SubscriptionID = f.sub
		req.Candidate.GroupID = f.group
		req.SubscriptionGroupQuotaDebitMultipliers = map[string]float64{f.group: 1}
	}
	return req
}

type meterCatalog struct{ key string }

func (c meterCatalog) ListCodexModels(_ context.Context, subject coreidentity.Subject) ([]domain.CodexCatalogEntry, error) {
	if subject.APIKeyID != c.key || subject.TenantID != meterTenant || subject.UserID != meterUser {
		return nil, fmt.Errorf("unexpected metered identity")
	}
	return nil, nil
}

// Exercise the gateway's API key middleware before registration, seal,
// delivery re-entry and posting. The in-process model catalog is empty.
func BenchmarkMeteredSettlement(b *testing.B) {
	benchmarkMeteredSettlement(b, true)
}

func BenchmarkMeteredSettlementNoSnapshot(b *testing.B) {
	benchmarkMeteredSettlement(b, false)
}

func benchmarkMeteredSettlement(b *testing.B, snapshots bool) {
	addr := os.Getenv("DAI_TEST_REDIS_ADDR")
	if snapshots && addr == "" {
		b.Skip("set DAI_TEST_REDIS_ADDR to a test Redis instance")
	}
	for _, sub := range []bool{false, true} {
		for _, rows := range []int{40, 30000} {
			name := "key"
			if sub {
				name = "key+subscription"
			}
			b.Run(fmt.Sprintf("%s/%d", name, rows), func(b *testing.B) {
				ctx := b.Context()
				f := newMeterFixture(b, ctx, sub)
				if _, err := f.pool.Exec(ctx, `INSERT INTO ai_api_keys(id,owner_type,tenant_id,group_id,key_hash,key_ciphertext,name)
SELECT md5(i::text)::uuid,'tenant',$1,$2,md5(i::text),'test','fixture' FROM generate_series(1,$3::int) i`, meterTenant, f.group, rows-1); err != nil {
					b.Fatal(err)
				}
				if sub {
					if _, err := f.pool.Exec(ctx, `INSERT INTO ai_sub_subscriptions(tenant_id,user_id,plan_id,order_id,plan_name_snapshot,duration_days,total_limit_micro)
SELECT $1,$2,gen_random_uuid(),gen_random_uuid(),'fixture',30,1000000 FROM generate_series(1,$3::int)`, meterTenant, meterUser, rows-1); err != nil {
						b.Fatal(err)
					}
				}
				if _, err := f.pool.Exec(ctx, "ANALYZE ai_api_keys; ANALYZE ai_sub_subscriptions"); err != nil {
					b.Fatal(err)
				}
				var cache *apikey.Cache
				if snapshots {
					client := redis.NewClient(&redis.Options{Addr: addr})
					b.Cleanup(func() { _ = client.Close() })
					cache = apikey.NewCache(client)
					f.store.WithAPIKeyCacheInvalidator(cache)
				}
				gw := gateway.New(gateway.Deps{
					Logger: zap.NewNop(), Postgres: f.pool, Queries: dbgen.New(f.pool),
					APIKeyCache: cache, CodexCatalog: meterCatalog{key: f.key},
				})
				router := chi.NewRouter()
				gw.Routes(router)
				authReq := httptest.NewRequestWithContext(ctx, http.MethodGet, "/v1/codex/models", nil)
				authReq.Header.Set("Authorization", "Bearer "+f.rawKey)
				var durations []time.Duration
				for b.Loop() {
					start := time.Now()
					res := httptest.NewRecorder()
					router.ServeHTTP(res, authReq)
					if res.Code != http.StatusOK {
						b.Fatalf("gateway authentication status %d: %s", res.Code, res.Body.String())
					}
					req := f.request(fmt.Sprintf("meter-%d", len(durations)))
					if err := f.store.Execute(ctx, req); err != nil {
						b.Fatal(err)
					}
					if err := f.store.Log(ctx, req); err != nil {
						b.Fatal(err)
					}
					if err := f.store.Log(ctx, req); err != nil {
						b.Fatal(err)
					}
					if n, e := f.store.DrainSettlements(ctx, 1); e != nil || n != 1 {
						b.Fatalf("drained %d: %v", n, e)
					}
					durations = append(durations, time.Since(start))
				}
				sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
				b.ReportMetric(float64(durations[(99*b.N+99)/100-1].Microseconds())/1000, "p99-ms")
				b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "posted/s")
				n := int64(b.N)
				var posted, quota int64
				if err := f.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM bill_settlements WHERE state='posted'),quota_used FROM ai_api_keys WHERE id=$1`, f.key).Scan(&posted, &quota); err != nil || posted != n || quota != 5*n {
					b.Fatalf("posted=%d quota=%d err=%v", posted, quota, err)
				}
				f.checkChargeJournal(b, ctx, b.N)
				userSpent := 20 * n
				if sub {
					userSpent = 0
					var total, five, seven int64
					if err := f.pool.QueryRow(ctx, "SELECT total_used_micro,win5h_used_micro,win7d_used_micro FROM ai_sub_subscriptions WHERE id=$1", f.sub).Scan(&total, &five, &seven); err != nil || total != 20*n || five != total || seven != total {
						b.Fatalf("subscription=%d/%d/%d err=%v", total, five, seven, err)
					}
				}
				if accountBalance(b, ctx, f.pool, meterTenant) != meterOpening-10*n || accountBalance(b, ctx, f.pool, meterUser) != meterOpening-userSpent {
					b.Fatal("balance mismatch")
				}
				if cache != nil {
					if _, hit := cache.Get(ctx, apikey.Hash(f.rawKey)); hit {
						b.Fatal("final quota eviction missing")
					}
				}
			})
		}
	}
}

// Verify each operation separately so a missing debit and a doubled debit
// on another request cannot cancel each other out in the benchmark results.
func (f meterFixture) checkChargeJournal(t testing.TB, ctx context.Context, n int) {
	t.Helper()
	type meter struct{ account, name string }
	expected := map[meter]int64{{meterTenant, "balance"}: -10, {f.key, "api_key"}: 5}
	if f.sub == "" {
		expected[meter{meterUser, "balance"}] = -20
	} else {
		for _, w := range []string{"subscription_total", "subscription_5h", "subscription_7d"} {
			expected[meter{f.sub, w}] = 20
		}
	}
	pending := make(map[string]map[meter]bool, n)
	for i := 0; i < n; i++ {
		pending[fmt.Sprintf("meter-%d", i)] = map[meter]bool{}
	}
	rows, err := f.pool.Query(ctx, "SELECT operation_id,account_id,meter,delta FROM bill_journal WHERE reason='usage_charge'")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var op string
		var m meter
		var delta int64
		if err := rows.Scan(&op, &m.account, &m.name, &delta); err != nil {
			t.Fatal(err)
		}
		seen, ok := pending[op]
		want, known := expected[m]
		if !ok || !known || seen[m] || delta != want {
			t.Fatalf("unexpected ledger entry op=%s meter=%v delta=%d", op, m, delta)
		}
		seen[m] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for op, seen := range pending {
		if len(seen) != len(expected) {
			t.Fatalf("missing postings for %s: got %d want %d", op, len(seen), len(expected))
		}
	}
}
