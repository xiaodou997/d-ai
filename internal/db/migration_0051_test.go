package db_test

import (
	"context"
	"os"
	"testing"

	"xiaodou/dai/internal/dbtest"
)

func TestMigration0051ProtectsAttributedWebMediaAndPreservesAPIAssets(t *testing.T) {
	baseline := schema47Baseline(t)
	for _, p := range []string{"0048_20261018_workspace_assistants.sql", "0049_20261018_assistant_sharing.sql", "0050_20261018_assistant_runtime.sql"} {
		raw, e := os.ReadFile("changes/" + p)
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
 INSERT INTO iam_accounts(user_id,tenant_id,username,password_hash,user_type) VALUES('u','t','u','test',4);
 INSERT INTO ai_async_tasks(id,task_type,tenant_id,user_id,model_code,input_payload,result_payload,status) VALUES('51000000-0000-4000-8000-000000000001','console.images.generation','t','u','model','{}','{"data":[{"asset_ref":"media://51000000-0000-4000-8000-000000000002","url":"https://example.test/v1/files/content/web-token"},{"asset_ref":"media://51000000-0000-4000-8000-000000000003","url":"https://example.test/v1/files/content/forged-token"},{"url":"https://example.test/runtime/v1/images/assets/legacy-id?key=old"}]}','completed');
 INSERT INTO file_assets(id,storage_key,content_type,size_bytes,expires_at) VALUES('51000000-0000-4000-8000-000000000002','web','image/png',10,now()+interval '1 day'),('51000000-0000-4000-8000-000000000003','api','image/png',10,now()+interval '1 day');
 INSERT INTO file_access_links(token_hash,asset_id,expires_at) VALUES(sha256(convert_to('web-token','UTF8')),'51000000-0000-4000-8000-000000000002',now()+interval '1 day'),(decode('02','hex'),'51000000-0000-4000-8000-000000000003',now()+interval '1 day');`)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile("changes/0051_20261018_workspace_assets.sql")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = conn.Exec(ctx, string(raw)); e != nil {
		t.Fatal(e)
	}
	var private, owned bool
	var task string
	if e = conn.QueryRow(ctx, `SELECT private_web,web_task_id::text FROM file_assets WHERE storage_key='web'`).Scan(&private, &task); e != nil || !private || task != "51000000-0000-4000-8000-000000000001" {
		t.Fatal(private, task, e)
	}
	if e = conn.QueryRow(ctx, `SELECT owner_only FROM ai_async_tasks WHERE id=$1`, task).Scan(&owned); e != nil || !owned {
		t.Fatal(owned, e)
	}
	var count int
	if e = conn.QueryRow(ctx, `SELECT count(*) FROM file_access_links`).Scan(&count); e != nil || count != 1 {
		t.Fatal("public web link survived or API link lost", count, e)
	}
	if e = conn.QueryRow(ctx, `SELECT count(*) FROM ai_workspace_private_legacy_media WHERE asset_id='legacy-id'`).Scan(&count); e != nil || count != 1 {
		t.Fatal("ephemeral bypass", count, e)
	}
	if e = conn.QueryRow(ctx, `SELECT count(*) FROM ai_workspace_files`).Scan(&count); e != nil || count != 0 {
		t.Fatal("temporary assets promoted without consent", count, e)
	}
	if _, e = conn.Exec(ctx, string(raw)); e == nil {
		t.Fatal("wrong source version accepted")
	}
	if _, e = conn.Exec(ctx, "ROLLBACK"); e != nil {
		t.Fatal(e)
	}
}
