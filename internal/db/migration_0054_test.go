package db_test

import (
	"context"
	"os"
	"testing"
	"xiaodou/dai/internal/dbtest"
)

func TestMigration0054DoesNotAuthorizeHistoricalDebug(t *testing.T) {
	baseline := schema47Baseline(t)
	for _, name := range []string{"0048_20261018_workspace_assistants.sql", "0049_20261018_assistant_sharing.sql", "0050_20261018_assistant_runtime.sql", "0051_20261018_workspace_assets.sql", "0052_20261018_generated_image_retention.sql", "0053_20261018_workspace_projects.sql"} {
		raw, e := os.ReadFile("changes/" + name)
		if e != nil {
			t.Fatal(e)
		}
		baseline += "\n" + string(raw)
	}
	ctx := t.Context()
	pool, cleanup, e := dbtest.OpenIsolatedSchemaPool(ctx, dbtest.PoolOptions{SchemaSQL: baseline, MaxConns: 2})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = cleanup(context.Background()) })
	conn, e := pool.Acquire(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer conn.Release()
	_, e = conn.Exec(ctx, `INSERT INTO ai_debug_sessions(id,tenant_id,created_by,expires_at) VALUES('54000000-0000-4000-8000-000000000001','old','admin',now()+interval '1 hour'); INSERT INTO ai_request_debug_payloads(created_at,request_id,session_id,content_gzip,original_bytes,truncated) VALUES(now(),'historical','54000000-0000-4000-8000-000000000001','legacy',6,false);`)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile("changes/0054_20261018_workspace_diagnostics.sql")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = conn.Exec(ctx, string(raw)); e != nil {
		t.Fatal(e)
	}
	for _, sql := range []string{`SELECT version=54 FROM dai_schema_metadata WHERE singleton`, `SELECT count(*)=1 FROM ai_request_debug_payloads WHERE request_id='historical'`, `SELECT count(*)=0 FROM ai_workspace_diagnostic_grants`, `SELECT count(*)=0 FROM ai_workspace_diagnostic_payloads`, `SELECT count(*)=0 FROM ai_workspace_diagnostic_captures`} {
		var okay bool
		if e = conn.QueryRow(ctx, sql).Scan(&okay); e != nil || !okay {
			t.Fatal(sql, okay, e)
		}
	}
	if _, e = conn.Exec(ctx, string(raw)); e == nil {
		t.Fatal("migration applied twice")
	}
	_, _ = conn.Exec(ctx, "ROLLBACK")
}
