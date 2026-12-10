package db_test

import (
	"context"
	"os"
	"testing"

	"xiaodou/dai/internal/dbtest"
)

func TestMigration0049PreservesTemplatesAndRequiresExplicitConsent(t *testing.T) {
	ctx := t.Context()
	m48, err := os.ReadFile("changes/0048_20261018_workspace_assistants.sql")
	if err != nil {
		t.Fatal(err)
	}
	// Use the real 47 baseline plus migration 48, not a current schema with a
	// rewritten metadata version, so missing upgrade DDL cannot be concealed.
	pool, cleanup, err := dbtest.OpenIsolatedSchemaPool(ctx, dbtest.PoolOptions{MaxConns: 2, SchemaSQL: schema47Baseline(t) + "\n" + string(m48)})
	if err != nil {
		t.Fatal("real PostgreSQL is required:", err)
	}
	t.Cleanup(func() { _ = cleanup(context.Background()) })
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	_, err = conn.Exec(ctx, `INSERT INTO iam_tenants(tenant_id,tenant_name) VALUES('migration49','Migration49');
 UPDATE ai_assistant_drafts SET definition=jsonb_set(definition,'{name}','"maintained template"') WHERE assistant_id='48a00000-0000-4000-8000-000000000001';`)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("changes/0049_20261018_assistant_sharing.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, string(raw)); err != nil {
		t.Fatal(err)
	}
	var version, count int
	var name string
	if err := conn.QueryRow(ctx, `SELECT version FROM dai_schema_metadata WHERE singleton`).Scan(&version); err != nil || version != 49 {
		t.Fatal("version", version, err)
	}
	if err := conn.QueryRow(ctx, `SELECT definition->>'name' FROM ai_assistant_drafts WHERE assistant_id='48a00000-0000-4000-8000-000000000001'`).Scan(&name); err != nil || name != "maintained template" {
		t.Fatal("overwrote template", name, err)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM ai_assistants a JOIN ai_assistant_versions v ON v.id=a.current_version_id`).Scan(&count); err != nil || count != 6 {
		t.Fatal("lost publications", count, err)
	}
	if err := conn.QueryRow(ctx, `SELECT (SELECT count(*) FROM ai_assistant_tenant_settings)+(SELECT count(*) FROM ai_assistant_tenant_grants)+(SELECT count(*) FROM ai_assistant_submissions)`).Scan(&count); err != nil || count != 0 {
		t.Fatal("migration created consent or content", count, err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO ai_assistant_tenant_settings(assistant_id,tenant_id,enabled,revision) VALUES('48a00000-0000-4000-8000-000000000001','migration49',true,1)`); err == nil {
		t.Fatal("enabled without accepted version")
	}
	if _, err := conn.Exec(ctx, `INSERT INTO ai_assistant_tenant_settings(assistant_id,tenant_id,enabled,revision,accepted_version_id) VALUES('48a00000-0000-4000-8000-000000000001','migration49',true,1,'48b00000-0000-4000-8000-000000000002')`); err == nil {
		t.Fatal("accepted another assistant version")
	}
	if _, err := conn.Exec(ctx, string(raw)); err == nil {
		t.Fatal("migration accepted wrong source version")
	}
	if _, err := conn.Exec(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, `SELECT version FROM dai_schema_metadata WHERE singleton`).Scan(&version); err != nil || version != 49 {
		t.Fatal("failed migration changed version", version, err)
	}
}
