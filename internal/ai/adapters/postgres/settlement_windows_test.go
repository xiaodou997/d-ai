package postgres

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestSubscriptionSettlementUsesDebitedWindows(t *testing.T) {
	ctx := t.Context()
	f := newMeterFixture(t, ctx, true)
	// A nil age leaves the window uninitialized. A nil limit disables it.
	const fiveOld, sevenOld = int64(13), int64(31)
	type window struct {
		limit, age     any
		reset, advance bool
	}
	live := window{1000, "1 hour", false, false}
	disabled := window{nil, nil, false, false}
	for _, tc := range []struct {
		name        string
		five, seven window
	}{
		{"live", live, live},
		{"first-debit", window{1000, nil, true, false}, window{1000, nil, true, false}},
		{"five-expired", window{1000, "6 hours", true, false}, live},
		{"seven-expired", live, window{1000, "8 days", true, false}},
		{"disabled", disabled, disabled},
		{"disabled-with-history", window{nil, "6 hours", false, false}, live},
		{"refund-after-five-roll", window{1000, "1 hour", false, true}, live},
		{"refund-after-seven-roll", live, window{1000, "1 day", false, true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var start5, start7 pgtype.Timestamptz
			if err := f.pool.QueryRow(ctx, `UPDATE ai_sub_subscriptions SET window_5h_limit_micro=$2,window_7d_limit_micro=$3,
 win5h_start=now()-($4::text)::interval,win7d_start=now()-($5::text)::interval,total_used_micro=100,win5h_used_micro=$6,win7d_used_micro=$7
 WHERE id=$1 RETURNING win5h_start,win7d_start`, f.sub, tc.five.limit, tc.seven.limit, tc.five.age, tc.seven.age, fiveOld, sevenOld).Scan(&start5, &start7); err != nil {
				t.Fatal(err)
			}
			r := f.request(tc.name)
			if err := f.store.Log(ctx, r); err != nil {
				t.Fatal(err)
			}
			if n, err := f.store.DrainSettlements(ctx, 1); err != nil || n != 1 {
				t.Fatal(n, err)
			}
			check := func(phase string, total, five, seven int64) {
				t.Helper()
				var gotTotal, got5, got7 int64
				var state string
				if err := f.pool.QueryRow(ctx, `SELECT state,total_used_micro,win5h_used_micro,win7d_used_micro FROM bill_settlements s JOIN ai_sub_subscriptions u ON u.id=$2 WHERE s.request_id=$1`, r.RequestID, f.sub).Scan(&state, &gotTotal, &got5, &got7); err != nil || phase != state || total != gotTotal || five != got5 || seven != got7 {
					t.Fatalf("state=%s usage=%d/%d/%d err=%v", state, gotTotal, got5, got7, err)
				}
			}
			amount := func(w window) int64 {
				if w.limit == nil {
					return 0
				}
				return 20
			}
			prior := func(w window, n int64) int64 {
				if w.reset {
					return 0
				}
				return n
			}
			base5, base7 := prior(tc.five, fiveOld), prior(tc.seven, sevenOld)
			check("posted", 120, base5+amount(tc.five), base7+amount(tc.seven))
			var receiptOK bool
			if err := f.pool.QueryRow(ctx, `SELECT subscription_windows=jsonb_build_object(
 'win5h_start',CASE WHEN $2::bool THEN posted_at ELSE $3::timestamptz END,
 'win7d_start',CASE WHEN $4::bool THEN posted_at ELSE $5::timestamptz END,
 'win5h_debit',$6::bigint,'win7d_debit',$7::bigint)
 FROM bill_settlements WHERE request_id=$1`, r.RequestID, tc.five.reset, start5, tc.seven.reset, start7, amount(tc.five), amount(tc.seven)).Scan(&receiptOK); err != nil || !receiptOK {
				t.Fatalf("wrong sealed window receipt: %v", err)
			}
			if tc.five.advance {
				if _, err := f.pool.Exec(ctx, "UPDATE ai_sub_subscriptions SET win5h_start=now(),win5h_used_micro=77 WHERE id=$1", f.sub); err != nil {
					t.Fatal(err)
				}
				base5 = 77
			}
			if tc.seven.advance {
				if _, err := f.pool.Exec(ctx, "UPDATE ai_sub_subscriptions SET win7d_start=now(),win7d_used_micro=99 WHERE id=$1", f.sub); err != nil {
					t.Fatal(err)
				}
				base7 = 99
			}
			for range 2 {
				if err := f.store.Refund(ctx, r.RequestID, "test", "operator"); err != nil {
					t.Fatal(err)
				}
			}
			check("refunded", 100, base5, base7)
			var j int
			var net int64
			if err := f.pool.QueryRow(ctx, `SELECT count(*),sum(delta) FROM bill_journal WHERE account_id=$1 AND meter='subscription_total' AND operation_id IN ($2,'refund:'||$2)`, f.sub, r.RequestID).Scan(&j, &net); err != nil || j != 2 || net != 0 {
				t.Fatalf("total journal count=%d net=%d err=%v", j, net, err)
			}
			if accountBalance(t, ctx, f.pool, meterTenant) != meterOpening || accountBalance(t, ctx, f.pool, meterUser) != meterOpening {
				t.Fatal("cash not restored")
			}
		})
	}
}

func TestUnmatchedSubscriptionRollsBackEarlierMeters(t *testing.T) {
	for _, kind := range []string{"noncanonical", "missing"} {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			f := newMeterFixture(t, ctx, true)
			id := "00000000-1111-4222-8333-000000000000"
			if kind == "noncanonical" {
				id = "{" + f.sub + "}"
			}
			r := f.request("bad-sub-" + id)
			r.SubscriptionID = id
			if err := f.store.Log(ctx, r); err != nil {
				t.Fatal(err)
			}
			if _, err := f.store.DrainSettlements(ctx, 1); err != nil {
				t.Fatal(err)
			}
			var ok bool
			if err := f.pool.QueryRow(ctx, `SELECT state='pending' AND attempts>0 AND NOT EXISTS(SELECT 1 FROM bill_journal WHERE operation_id=$1) FROM bill_settlements WHERE request_id=$1`, r.RequestID).Scan(&ok); err != nil || !ok {
				t.Fatal(ok, err)
			}
			if _, err := f.pool.Exec(ctx, `INSERT INTO bill_settlements(created_at,request_id,tenant_id,user_id,api_key_id,subscription_id,state,reason,key_due,subscription_due,posted_at)
 VALUES(now(),$1,$2,$3,$4,$5,'posted','fixture',5,20,now())`, "old-"+id, meterTenant, meterUser, f.key, id); err != nil {
				t.Fatal(err)
			}
			if _, err := f.pool.Exec(ctx, "UPDATE ai_api_keys SET quota_used=5 WHERE id=$1", f.key); err != nil {
				t.Fatal(err)
			}
			if err := f.store.Refund(ctx, "old-"+id, "test", "operator"); !errors.Is(err, pgx.ErrNoRows) {
				t.Fatal(err)
			}
			var quota int64
			if err := f.pool.QueryRow(ctx, "SELECT quota_used FROM ai_api_keys WHERE id=$1", f.key).Scan(&quota); err != nil || quota != 5 {
				t.Fatal(quota, err)
			}
			if accountBalance(t, ctx, f.pool, meterTenant) != meterOpening {
				t.Fatal("partial cash charge")
			}
		})
	}
}

// A window can expire without the next debit advancing its start. A historical
// receipt still matches the stored start, but must not reverse expired usage.
func TestSubscriptionRefundGuardsTotalAndExpiredWindows(t *testing.T) {
	ctx := t.Context()
	f := newMeterFixture(t, ctx, true)
	if _, err := f.pool.Exec(ctx, `UPDATE ai_sub_subscriptions SET win5h_start=now()-interval '6 hours',win7d_start=now()-interval '8 days',win5h_used_micro=40,win7d_used_micro=90,total_used_micro=19 WHERE id=$1`, f.sub); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO bill_settlements(created_at,request_id,tenant_id,user_id,api_key_id,subscription_id,state,reason,key_due,subscription_due,subscription_windows,posted_at)
SELECT now(),'historical',$2,$3,$4,id::text,'posted','fixture',5,20,jsonb_build_object('win5h_start',win5h_start,'win5h_debit',20,'win7d_start',win7d_start,'win7d_debit',20),now() FROM ai_sub_subscriptions WHERE id=$1`, f.sub, meterTenant, meterUser, f.key); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, "UPDATE ai_api_keys SET quota_used=5 WHERE id=$1", f.key); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Refund(ctx, "historical", "test", "operator"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	var q int64
	if err := f.pool.QueryRow(ctx, "SELECT quota_used FROM ai_api_keys WHERE id=$1", f.key).Scan(&q); err != nil || q != 5 {
		t.Fatal(q, err)
	}
	if _, err := f.pool.Exec(ctx, "UPDATE ai_sub_subscriptions SET total_used_micro=20 WHERE id=$1", f.sub); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Refund(ctx, "historical", "test", "operator"); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err := f.pool.QueryRow(ctx, `SELECT total_used_micro=0 AND win5h_used_micro=40 AND win7d_used_micro=90 AND (SELECT quota_used=0 FROM ai_api_keys WHERE id=$2) FROM ai_sub_subscriptions WHERE id=$1`, f.sub, f.key).Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
}
