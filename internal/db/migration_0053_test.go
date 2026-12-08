package db_test

import (
	"context"
	"os"
	"testing"
	"xiaodou/dai/internal/dbtest"
)

func TestMigration0053PreservesAssetsAndScopesProjectReferences(t *testing.T) {
	baseline := schema47Baseline(t)
	for _, name := range []string{"0048_20261018_workspace_assistants.sql", "0049_20261018_assistant_sharing.sql", "0050_20261018_assistant_runtime.sql", "0051_20261018_workspace_assets.sql", "0052_20261018_generated_image_retention.sql"} {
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
	_, e = conn.Exec(ctx, `INSERT INTO iam_tenants(tenant_id,tenant_name) VALUES('t','Tenant');
 INSERT INTO iam_accounts(user_id,tenant_id,username,password_hash,user_type) VALUES('u','t','u','test',4),('peer','t','peer','test',4);
 INSERT INTO ai_workspace_files(id,owner_scope,tenant_id,owner_user_id,name,content_type,size_bytes,checksum,state,mutation_scope,mutation_key,fingerprint) VALUES('53000000-0000-4000-8000-000000000001','user','t','u','existing','text/plain',10,repeat('a',64),'ready','old','old','old');`)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile("changes/0053_20261018_workspace_projects.sql")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = conn.Exec(ctx, string(raw)); e != nil {
		t.Fatal(e)
	}
	var okay bool
	for _, q := range []string{`SELECT version=53 FROM dai_schema_metadata WHERE singleton`, `SELECT name='existing' AND expires_at IS NULL FROM ai_workspace_files`, `SELECT count(*)=0 FROM ai_workspace_artifact_grants`} {
		if e = conn.QueryRow(ctx, q).Scan(&okay); e != nil || !okay {
			t.Fatal(q, okay, e)
		}
	}
	_, e = conn.Exec(ctx, `INSERT INTO ai_workspace_projects(id,tenant_id,user_id,title) VALUES('53000000-0000-4000-8000-000000000002','t','u','Project'); INSERT INTO ai_workspace_project_items(project_id,tenant_id,user_id,file_id) VALUES('53000000-0000-4000-8000-000000000002','t','u','53000000-0000-4000-8000-000000000001');`)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = conn.Exec(ctx, `UPDATE ai_workspace_project_items SET user_id='peer'`); e == nil {
		t.Fatal("cross owner association allowed")
	}
	if _, e = conn.Exec(ctx, string(raw)); e == nil {
		t.Fatal("migration ran twice")
	}
	_, _ = conn.Exec(ctx, "ROLLBACK")
}
