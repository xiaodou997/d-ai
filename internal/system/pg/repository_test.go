package pg

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	billingpg "xiaodou/dai/internal/billing/pg"
	"xiaodou/dai/internal/dbtest"
)

func TestSettlementHealthMatchesAdmissionAndRetainsUnresolvedWork(t *testing.T) {
	ctx := t.Context()
	pool, cleanup, err := dbtest.OpenIsolatedSchemaPool(ctx, dbtest.PoolOptions{MaxConns: 2})
	if err != nil {
		t.Skipf("database unavailable: %v", err)
	}
	t.Cleanup(func() { _ = cleanup(context.Background()) })
	repo := NewSystemRepository(pool)
	check := func(want bool) {
		t.Helper()
		var gate bool
		if err := pool.QueryRow(ctx, billingpg.SettlementAdmissionSQL).Scan(&gate); err != nil {
			t.Fatal(err)
		}
		h, err := repo.SettlementHealth(ctx)
		if err != nil || gate != want || h.AdmissionOpen != gate {
			t.Fatalf("gateway=%v want=%v dashboard=%+v err=%v", gate, want, h, err)
		}
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	check(true)
	exec(`UPDATE bill_record_control SET accepting=false`)
	check(false)
	h, err := repo.SettlementHealth(ctx)
	if err != nil || !h.ControlPaused || h.OldestPendingSeconds != 0 || len(h.Blockers) != 0 {
		t.Fatalf("paused: %+v %v", h, err)
	}
	exec(`UPDATE bill_record_control SET accepting=true`)
	old := time.Now().UTC().Add(-49 * time.Hour).Truncate(time.Millisecond)
	exec(`INSERT INTO bill_settlements(request_id,tenant_id,state,reason,created_at,sealed_at,user_due,tenant_due)
 VALUES('fresh','t1','pending','reported_usage',$1,now(),30,20),
 ('done','t1','waived','test',$1,$1,0,0)`, old)
	check(true)
	exec(`INSERT INTO bill_settlements(request_id,tenant_id,state,reason,created_at,sealed_at,last_error,attempts,user_due,tenant_due)
 VALUES('old','t2','review','reported_usage',$1,$1,'private storage error',10,50,40)`, old)
	check(false)
	h, err = repo.SettlementHealth(ctx)
	if err != nil || h.PendingCount != 1 || h.OverdueCount != 0 || h.ReviewCount != 1 || h.OpenTenantDueMicro != 60 ||
		h.OpenUserDueMicro != 80 || h.BlockerTenants != 1 || h.ControlPaused || len(h.Blockers) != 1 || h.Blockers[0].RequestID != "old" ||
		h.Blockers[0].Attempts != 10 || h.Blockers[0].CreatedTime != old.UnixMilli() {
		t.Fatalf("old review: %+v %v", h, err)
	}
	body, err := json.Marshal(h)
	if err != nil || strings.Contains(string(body), "private storage error") {
		t.Fatalf("storage error exposed: %s %v", body, err)
	}
	exec(`INSERT INTO bill_settlements(request_id,tenant_id,state,reason,created_at,sealed_at,available_at)
 SELECT 'pending-'||n,'t3','pending','reported_usage',now()-interval '1 hour',now()-n*interval '1 minute',now()+interval '1 minute'
 FROM generate_series(1,24) n`)
	h, err = repo.SettlementHealth(ctx)
	if err != nil || h.OverdueCount != 24 || h.PendingCount != 25 || h.OldestPendingSeconds < 1440 ||
		h.BlockerTenants != 2 || len(h.Blockers) != 21 || h.Blockers[1].RequestID != "pending-24" {
		t.Fatalf("bounded sample: %+v %v", h, err)
	}
	exec(`UPDATE bill_settlements SET state='pending',available_at=now() WHERE request_id='old'`)
	check(false)
	h, err = repo.SettlementHealth(ctx)
	if err != nil || h.ReviewCount != 0 || h.OverdueCount != 25 {
		t.Fatalf("pending alone must still block: %+v %v", h, err)
	}
}
