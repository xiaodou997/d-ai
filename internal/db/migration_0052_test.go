package db_test

import (
	"context"
	"os"
	"testing"
	"xiaodou/dai/internal/dbtest"
)

func TestMigration0052CapsGeneratedImagesWithoutExpiringUploadsOrText(t *testing.T) {
	baseline := schema47Baseline(t)
	for _, name := range []string{"0048_20261018_workspace_assistants.sql", "0049_20261018_assistant_sharing.sql", "0050_20261018_assistant_runtime.sql", "0051_20261018_workspace_assets.sql"} {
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
 INSERT INTO iam_accounts(user_id,tenant_id,username,password_hash,user_type) VALUES('u','t','u','test',4);
 INSERT INTO ai_async_tasks(id,task_type,tenant_id,user_id,model_code,input_payload,status,created_at,expires_at) VALUES
 ('52000000-0000-4000-8000-000000000001','console.images.generation','t','u','model','{}','completed',now()-interval '2 days',now()+interval '7 days'),
 ('52000000-0000-4000-8000-000000000002','api.images.edit','t','u','model','{}','completed',now()-interval '2 days',now()+interval '7 days'),
 ('52000000-0000-4000-8000-000000000003','api.chat.completions','t','u','model','{}','completed',now()-interval '2 days',now()+interval '7 days');
 INSERT INTO ai_workspace_files(id,owner_scope,tenant_id,owner_user_id,name,content_type,size_bytes,checksum,state,mutation_scope,mutation_key,fingerprint,created_at) SELECT ('52000000-0000-4000-8000-00000000000'||n)::uuid,'user','t','u','file','image/png',10,repeat('a',64),'ready','save',n::text,'fp',now()-interval '2 days' FROM generate_series(4,6) n;
 INSERT INTO ai_workspace_artifacts(file_id,owner_scope,tenant_id,owner_key,kind,source_kind,source_id,output_index) VALUES
 ('52000000-0000-4000-8000-000000000004','user','t','u','image','image_task','52000000-0000-4000-8000-000000000001',0),
 ('52000000-0000-4000-8000-000000000005','user','t','u','text','message','52000000-0000-4000-8000-000000000003',0);
 INSERT INTO file_assets(id,storage_key,content_type,size_bytes,expires_at,private_web,web_task_id,created_at) VALUES
 ('52000000-0000-4000-8000-000000000007','web','image/png',10,now()+interval '7 days',true,'52000000-0000-4000-8000-000000000001',now()-interval '2 days');`)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile("changes/0052_20261018_generated_image_retention.sql")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = conn.Exec(ctx, string(raw)); e != nil {
		t.Fatal(e)
	}
	var okay bool
	for _, query := range []string{
		`SELECT count(*)=2 FROM ai_async_tasks WHERE expires_at<now()`,
		`SELECT expires_at>now() FROM ai_async_tasks WHERE task_type='api.chat.completions'`,
		`SELECT expires_at<now() FROM ai_workspace_files WHERE mutation_key='4'`,
		`SELECT count(*)=2 FROM ai_workspace_files WHERE expires_at IS NULL`,
		`SELECT expires_at<now() FROM file_assets WHERE storage_key='web'`,
		`SELECT value->>'hours'='24' FROM sys_settings WHERE key='generated_image_retention'`,
		`SELECT version=52 FROM dai_schema_metadata WHERE singleton`,
	} {
		if e = conn.QueryRow(ctx, query).Scan(&okay); e != nil || !okay {
			t.Fatal(query, okay, e)
		}
	}
	if _, e = conn.Exec(ctx, `UPDATE ai_workspace_files SET expires_at=now()+interval '1 day' WHERE mutation_key='4'`); e == nil {
		t.Fatal("generated deadline can be extended")
	}
	if _, e = conn.Exec(ctx, string(raw)); e == nil {
		t.Fatal("migration ran twice")
	}
	_, _ = conn.Exec(ctx, "ROLLBACK")
}
