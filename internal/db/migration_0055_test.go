package db_test

import (
	"context"
	"os"
	"testing"
	"xiaodou/dai/internal/dbtest"
)

func TestMigration0055CreatesPrivatePresentationHistory(t *testing.T) {
	baseline := schema47Baseline(t)
	for _, name := range []string{"0048_20261018_workspace_assistants.sql", "0049_20261018_assistant_sharing.sql", "0050_20261018_assistant_runtime.sql", "0051_20261018_workspace_assets.sql", "0052_20261018_generated_image_retention.sql", "0053_20261018_workspace_projects.sql", "0054_20261018_workspace_diagnostics.sql"} {
		raw, e := os.ReadFile("changes/" + name)
		if e != nil {
			t.Fatal(e)
		}
		baseline += "\n" + string(raw)
	}
	pool, cleanup, e := dbtest.OpenIsolatedSchemaPool(t.Context(), dbtest.PoolOptions{SchemaSQL: baseline, MaxConns: 2})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = cleanup(context.Background()) })
	conn, e := pool.Acquire(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	defer conn.Release()
	raw, e := os.ReadFile("changes/0055_20261020_workspace_presentations.sql")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = conn.Exec(t.Context(), string(raw)); e != nil {
		t.Fatal(e)
	}
	var version int
	if e = conn.QueryRow(t.Context(), `SELECT version FROM dai_schema_metadata WHERE singleton`).Scan(&version); e != nil || version != 55 {
		t.Fatal(version, e)
	}
	if _, e = conn.Exec(t.Context(), string(raw)); e == nil {
		t.Fatal("migration must refuse a second application")
	}
	_, _ = conn.Exec(t.Context(), "ROLLBACK")
}
