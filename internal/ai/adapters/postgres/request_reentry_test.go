package postgres

import (
	"context"
	"testing"

	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/serving"
	"xiaodou/dai/internal/ai/testsupport"
)

type countSeals struct{ calls int }

func (b *countSeals) Calculate(_ context.Context, _ *serving.Request) (domain.BillingResult, error) {
	b.calls++
	return domain.BillingResult{UserChargedMicro: 10}, nil
}

func TestSealedRequestKeepsPriceAndRecordsLateDelivery(t *testing.T) {
	ctx := t.Context()
	pool, clean, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clean(context.Background()) })
	biller := &countSeals{}
	s := NewRequestStore(pool, biller, nil)
	req := usageCompletionRequest("late", "late-tenant", "late-user")
	if err := s.Log(ctx, req); err != nil {
		t.Fatal(err)
	}
	req.ClientDeliveryState = domain.ClientDeliveryWriteFailed
	req.CancellationOrigin = domain.CancellationClient
	for range 2 {
		if err := s.Log(ctx, req); err != nil {
			t.Fatal(err)
		}
	}
	var due, n int64
	var delivery string
	err = pool.QueryRow(ctx, `SELECT s.user_due,r.delivery_state,d.interruptions FROM bill_settlements s JOIN ai_requests r USING(created_at,request_id)
JOIN bill_daily_totals d ON d.day=(s.created_at AT TIME ZONE 'UTC')::date AND d.user_id=s.user_id AND d.tenant_id=s.tenant_id WHERE s.request_id='late'`).Scan(&due, &delivery, &n)
	if err != nil || due != 10 || n != 1 || delivery != string(domain.ClientDeliveryWriteFailed) || biller.calls != 1 {
		t.Fatalf("calls=%d due=%d delivery=%s interruptions=%d err=%v", biller.calls, due, delivery, n, err)
	}
	// An independent caller with the same id has no in-memory price receipt.
	// It must still populate BillingResult without changing the sealed charge.
	replay := usageCompletionRequest("late", "late-tenant", "late-user")
	replay.ClientDeliveryState = domain.ClientDeliveryWriteFailed
	replay.CancellationOrigin = domain.CancellationClient
	if err := s.Log(ctx, replay); err != nil {
		t.Fatal(err)
	}
	if biller.calls != 2 || replay.BillingResult.UserChargedMicro != 10 {
		t.Fatalf("independent replay calls=%d result=%+v", biller.calls, replay.BillingResult)
	}

}
