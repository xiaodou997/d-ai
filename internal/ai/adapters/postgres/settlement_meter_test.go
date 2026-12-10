package postgres

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestSettlementUUIDKeepsHistoricalTextEquality(t *testing.T) {
	const good = "abcdefab-1234-4abc-89ab-000000000000"
	for _, s := range []string{good, "00000000-0000-0000-0000-000000000000", strings.ToUpper(good), strings.ReplaceAll(good, "-", ""), "{" + good + "}", good + " ", "bad", ""} {
		id, err := settlementUUID(s)
		switch s {
		case good, "00000000-0000-0000-0000-000000000000":
			if err != nil || !id.Valid || id.String() != s {
				t.Fatalf("%q: id=%v err=%v", s, id, err)
			}
		default:
			if !errors.Is(err, pgx.ErrNoRows) {
				t.Fatalf("%q: want no match, got %v", s, err)
			}
		}
	}
}

func TestKeySettlementRefundConservesCashAndQuota(t *testing.T) {
	ctx := t.Context()
	f := newMeterFixture(t, ctx, false)
	r := f.request("meter-refund")
	if err := f.store.Execute(ctx, r); err != nil {
		t.Fatal(err)
	}
	defer r.RecordLeaseStop()
	for range 2 {
		if err := f.store.Log(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := f.store.DrainSettlements(ctx, 2); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	assertState := func(state string, used, tenant, user, entries int64) {
		t.Helper()
		var st string
		var q, j int64
		if err := f.pool.QueryRow(ctx, `SELECT state,(SELECT quota_used FROM ai_api_keys WHERE id=$2),(SELECT count(*) FROM bill_journal WHERE meter='api_key' AND operation_id IN ($1,'refund:'||$1)) FROM bill_settlements WHERE request_id=$1`, r.RequestID, f.key).Scan(&st, &q, &j); err != nil || st != state || used != q || j != entries {
			t.Fatalf("state=%s quota=%d key journal=%d err=%v", st, q, j, err)
		}
		if accountBalance(t, ctx, f.pool, meterTenant) != tenant || accountBalance(t, ctx, f.pool, meterUser) != user {
			t.Fatal("unbalanced cash")
		}
	}
	assertState("posted", 5, meterOpening-10, meterOpening-20, 1)
	if _, err := f.pool.Exec(ctx, "UPDATE ai_api_keys SET quota_used=4 WHERE id=$1", f.key); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Refund(ctx, r.RequestID, "fixture", "tester"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	assertState("posted", 4, meterOpening-10, meterOpening-20, 1)
	if _, err := f.pool.Exec(ctx, "UPDATE ai_api_keys SET quota_used=5 WHERE id=$1", f.key); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := f.store.Refund(ctx, r.RequestID, "fixture", "tester"); err != nil {
			t.Fatal(err)
		}
	}
	assertState("refunded", 0, meterOpening, meterOpening, 2)
}

func TestNoncanonicalKeyIsNeverChargedOrRefunded(t *testing.T) {
	ctx := t.Context()
	f := newMeterFixture(t, ctx, false)
	r := f.request("legacy-key")
	r.Subject.APIKeyID = "{" + f.key + "}"
	if err := f.store.Log(ctx, r); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.DrainSettlements(ctx, 1); err != nil {
		t.Fatal(err)
	}
	var retried bool
	if err := f.pool.QueryRow(ctx, "SELECT state='pending' AND attempts=1 AND tenant_charged=0 AND user_charged=0 FROM bill_settlements WHERE request_id=$1", r.RequestID).Scan(&retried); err != nil || !retried {
		t.Fatal(retried, err)
	}
	if accountBalance(t, ctx, f.pool, meterTenant) != meterOpening || accountBalance(t, ctx, f.pool, meterUser) != meterOpening {
		t.Fatal("partial debit")
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO bill_settlements(created_at,request_id,tenant_id,api_key_id,state,reason,posted_at,key_due) VALUES(now(),'historical-key',$1,$2,'posted','test',now(),5)`, meterTenant, r.Subject.APIKeyID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, "UPDATE ai_api_keys SET quota_used=10 WHERE id=$1", f.key); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Refund(ctx, "historical-key", "fixture", "tester"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	var quota int64
	if err := f.pool.QueryRow(ctx, "SELECT quota_used FROM ai_api_keys WHERE id=$1", f.key).Scan(&quota); err != nil || quota != 10 {
		t.Fatal(quota, err)
	}
}
