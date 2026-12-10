package db_test

import (
	"context"
	"os"
	"testing"

	"xiaodou/dai/internal/dbtest"
)

func schema47Baseline(t *testing.T) string {
	t.Helper()
	return gitFile(t, repositoryRoot(t), "5aaa976a38fbe0da25054e56939aeaf730aba10a:internal/db/init.sql")
}

func TestMigration0048PreservesWorkspaceDataAndSeedsOnce(t *testing.T) {
	ctx := t.Context()
	pool, cleanup, err := dbtest.OpenIsolatedSchemaPool(ctx, dbtest.PoolOptions{MaxConns: 2, SchemaSQL: schema47Baseline(t)})
	if err != nil {
		t.Fatal("real PostgreSQL is required:", err)
	}
	t.Cleanup(func() { _ = cleanup(context.Background()) })
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	_, err = conn.Exec(ctx, `INSERT INTO iam_tenants(tenant_id,tenant_name) VALUES('migration48','Migration48');
 INSERT INTO iam_accounts(user_id,tenant_id,username,password_hash,user_type) VALUES('migration48-user','migration48','migration48-user','test',4);
 INSERT INTO ai_workspace_threads(id,owner_scope,tenant_id,user_id,target_model_code,title) VALUES('48000000-0000-4000-8000-000000000001','user','migration48','migration48-user','test-model','existing conversation');`)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("changes/0048_20261018_workspace_assistants.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, string(raw)); err != nil {
		t.Fatal(err)
	}
	var version, count int
	var title string
	if err := conn.QueryRow(ctx, `SELECT version FROM dai_schema_metadata WHERE singleton`).Scan(&version); err != nil || version != 48 {
		t.Fatal("migration version", version, err)
	}
	if err := conn.QueryRow(ctx, `SELECT title FROM ai_workspace_threads WHERE tenant_id='migration48'`).Scan(&title); err != nil || title != "existing conversation" {
		t.Fatal("lost legacy conversation", title, err)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM ai_assistants a JOIN ai_assistant_versions v ON v.id=a.current_version_id`).Scan(&count); err != nil || count != 6 {
		t.Fatal("seed publications", count, err)
	}
	if _, err := conn.Exec(ctx, `UPDATE ai_assistant_drafts SET definition=jsonb_set(definition,'{name}','"maintainer change"') WHERE assistant_id='48a00000-0000-4000-8000-000000000001'`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, string(raw)); err == nil {
		t.Fatal("migration ran twice")
	}
	if _, err := conn.Exec(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, `SELECT definition->>'name' FROM ai_assistant_drafts WHERE assistant_id='48a00000-0000-4000-8000-000000000001'`).Scan(&title); err != nil || title != "maintainer change" {
		t.Fatal("failed migration overwrote content")
	}
}
