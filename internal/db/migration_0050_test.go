package db_test

import (
	"context"
	"os"
	"testing"

	"xiaodou/dai/internal/dbtest"
)

func TestMigration0050PreservesLegacySessionsAndFreezesAssistantBindings(t *testing.T) {
	baseline := schema47Baseline(t)
	for _, path := range []string{"changes/0048_20261018_workspace_assistants.sql", "changes/0049_20261018_assistant_sharing.sql"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		baseline += "\n" + string(raw)
	}
	ctx := t.Context()
	pool, cleanup, err := dbtest.OpenIsolatedSchemaPool(ctx, dbtest.PoolOptions{MaxConns: 2, SchemaSQL: baseline})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cleanup(context.Background()) })
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	var legacyID, boundID string
	err = conn.QueryRow(ctx, `INSERT INTO ai_workspace_threads(owner_scope,tenant_id,user_id,target_model_code,title) VALUES('user','t','u','model','legacy') RETURNING id::text`).Scan(&legacyID)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("changes/0050_20261018_assistant_runtime.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, string(raw)); err != nil {
		t.Fatal(err)
	}
	var version int
	if err := conn.QueryRow(ctx, `SELECT version FROM dai_schema_metadata WHERE singleton`).Scan(&version); err != nil || version != 50 {
		t.Fatal(version, err)
	}
	var bound bool
	var title, values string
	if err := conn.QueryRow(ctx, `SELECT assistant_bound,title,assistant_values::text FROM ai_workspace_threads WHERE id=$1`, legacyID).Scan(&bound, &title, &values); err != nil || bound || title != "legacy" || values != "{}" {
		t.Fatal(bound, title, values, err)
	}
	if _, err := conn.Exec(ctx, `UPDATE ai_workspace_threads SET title='renamed',target_model_code='other' WHERE id=$1`, legacyID); err != nil {
		t.Fatal("legacy update", err)
	}
	err = conn.QueryRow(ctx, `INSERT INTO ai_workspace_threads(owner_scope,tenant_id,user_id,target_model_code,assistant_bound,assistant_id,assistant_version_id,assistant_values) VALUES('user','t','u','model',true,'48a00000-0000-4000-8000-000000000001','48b00000-0000-4000-8000-000000000001','{"topic":"original"}') RETURNING id::text`).Scan(&boundID)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{"assistant_bound=false", "user_id='other'", "tenant_id='other'", "target_model_code='other'", "assistant_values='{}'", "assistant_id='48a00000-0000-4000-8000-000000000002',assistant_version_id='48b00000-0000-4000-8000-000000000002'"} {
		if _, err := conn.Exec(ctx, `UPDATE ai_workspace_threads SET `+change+` WHERE id=$1`, boundID); err == nil {
			t.Fatal("mutable binding:", change)
		}
	}
	if _, err := conn.Exec(ctx, `UPDATE ai_workspace_threads SET title='renamed' WHERE id=$1`, boundID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `DELETE FROM ai_assistants WHERE id='48a00000-0000-4000-8000-000000000001'`); err != nil {
		t.Fatal(err)
	}
	var detached bool
	if err := conn.QueryRow(ctx, `SELECT assistant_bound,assistant_id IS NULL AND assistant_version_id IS NULL FROM ai_workspace_threads WHERE id=$1`, boundID).Scan(&bound, &detached); err != nil || !bound || !detached {
		t.Fatal("lost tombstone", bound, detached, err)
	}
	if _, err := conn.Exec(ctx, string(raw)); err == nil {
		t.Fatal("migration accepted incorrect source version")
	}
	if _, err := conn.Exec(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
}
