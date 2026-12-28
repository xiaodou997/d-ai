package db_test

import (
	"context"
	"os"
	"testing"

	"xiaodou/dai/internal/dbtest"
)

func TestMigration0057IndexesExistingRefunds(t *testing.T) {
	ctx := t.Context()
	baseline := gitFile(t, repositoryRoot(t), "992462ee:internal/db/init.sql")
	pool, clean, err := dbtest.OpenIsolatedSchemaPool(ctx, dbtest.PoolOptions{SchemaSQL: baseline, MaxConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clean(context.Background()) })
	if _, err = pool.Exec(ctx, `INSERT INTO bill_settlements(created_at, request_id, tenant_id, state, reason, posted_at, refunded_at, user_due, user_charged)
 VALUES(now()-interval '1 day','before-upgrade','t','refunded','reported_usage',now()-interval '1 day',now(),151,151)`); err != nil {
		t.Fatal(err)
	}
	ddl, err := os.ReadFile("changes/0057_20261228_settlement_refund_time.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, string(ddl)); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err = pool.QueryRow(ctx, `SELECT (SELECT version=57 FROM dai_schema_metadata WHERE singleton)
 AND (SELECT count(*)=1 FROM bill_settlements WHERE state='refunded' AND user_charged=151 AND refunded_at>posted_at)
 AND EXISTS (SELECT 1 FROM pg_index WHERE indexrelid='bill_settlements_refunds'::regclass AND indisvalid AND pg_get_expr(indpred,indrelid) LIKE '%refunded%')
 AND EXISTS (SELECT 1 FROM pg_inherits WHERE inhparent='bill_settlements_refunds'::regclass)`).Scan(&ok); err != nil || !ok {
		t.Fatalf("refund migration: %v %v", ok, err)
	}
}
