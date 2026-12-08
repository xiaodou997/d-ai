package db_test

import (
	"context"
	"os"
	"testing"

	"xiaodou/dai/internal/dbtest"
)

// Exercise the released v55 shape, including existing partitions with open work.
func TestMigration0056PreservesOpenSettlements(t *testing.T) {
	ctx := t.Context()
	baseline := gitFile(t, repositoryRoot(t), "85bb443d:internal/db/init.sql")
	pool, clean, err := dbtest.OpenIsolatedSchemaPool(ctx, dbtest.PoolOptions{SchemaSQL: baseline, MaxConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clean(context.Background()) })
	if _, err := pool.Exec(ctx, `INSERT INTO bill_settlements(created_at,request_id,tenant_id,state,reason)
 SELECT now(),s,'tenant',s,'test' FROM unnest(ARRAY['pending','waived','review']) s`); err != nil {
		t.Fatal(err)
	}
	sql, err := os.ReadFile("changes/0056_20261208_settlement_admission_index.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, string(sql)); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*)=3 AND bool_and(state=request_id) FROM bill_settlements)
 AND (SELECT version=56 FROM dai_schema_metadata WHERE singleton)
 AND EXISTS(SELECT 1 FROM pg_index WHERE indexrelid='bill_settlements_work'::regclass AND indisvalid
 AND pg_get_expr(indpred,indrelid) LIKE '%review%' AND pg_get_expr(indpred,indrelid) LIKE '%pending%')`).Scan(&ok); err != nil || !ok {
		t.Fatalf("invalid migrated state: %v %v", ok, err)
	}
}
