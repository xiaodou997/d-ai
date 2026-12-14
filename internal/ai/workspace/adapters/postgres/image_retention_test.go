package postgres_test

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/filestore"
	"xiaodou/dai/internal/ai/workspace/application"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

func TestImageRetentionPolicyIsSharedAndAdminOnly(t *testing.T) {
	f := assetsSetup(t)
	ctx := t.Context()
	s := application.NewImageRetentionService(f.store)
	if ttl, e := s.TTL(ctx); e != nil || ttl != 24*time.Hour {
		t.Fatal(ttl, e)
	}
	for _, actor := range []domain.Actor{user, tenant, peer, {UserID: "admin", Role: domain.RolePlatformAdmin, Delegated: true}} {
		if _, e := s.Update(ctx, actor, ports.ImageRetentionPolicy{Hours: 48}); !errors.Is(e, aierrors.ErrForbidden) {
			t.Fatal("non-admin changed retention", actor, e)
		}
	}
	for _, hours := range []int{0, -1, 721} {
		if _, e := s.Update(ctx, admin, ports.ImageRetentionPolicy{Hours: hours}); e == nil {
			t.Fatal("invalid/unlimited retention", hours)
		}
	}
	if _, e := s.Update(ctx, admin, ports.ImageRetentionPolicy{Hours: 48}); e != nil {
		t.Fatal(e)
	}
	second := application.NewImageRetentionService(f.store)
	if ttl, e := second.TTL(ctx); e != nil || ttl != 48*time.Hour {
		t.Fatal("another instance did not see policy", ttl, e)
	}
	var by string
	if e := f.pool.QueryRow(ctx, `SELECT updated_by FROM sys_settings WHERE key='generated_image_retention'`).Scan(&by); e != nil || by != admin.UserID {
		t.Fatal(by, e)
	}
}

func TestSavedGeneratedImagesKeepSourceDeadlineAndExpiredCopiesAreRemoved(t *testing.T) {
	f := assetsSetup(t)
	ctx := t.Context()
	task := uuid.NewString()
	deadline := time.Now().UTC().Add(12 * time.Hour).Truncate(time.Microsecond)
	_, e := f.pool.Exec(ctx, `INSERT INTO ai_async_tasks(id,task_type,tenant_id,user_id,model_code,input_payload,status,expires_at) VALUES($1,'console.images.generation','t1','u1','image','{}','completed',$2)`, task, deadline)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := f.files.NormalizeImageResponse(filestore.WithImageExpiry(filestore.WithPrivateWebTask(ctx, task), &deadline), []byte(`{"data":[{"b64_json":"`+base64.StdEncoding.EncodeToString(assetPNG(t))+`"}]}`), "url")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.pool.Exec(ctx, `UPDATE ai_async_tasks SET result_payload=$2 WHERE id=$1`, task, raw); e != nil {
		t.Fatal(e)
	}
	var temporaryDeadline time.Time
	if e = f.pool.QueryRow(ctx, `SELECT expires_at FROM file_assets WHERE web_task_id=$1`, task).Scan(&temporaryDeadline); e != nil || !temporaryDeadline.Equal(deadline) {
		t.Fatal("temporary image extended deadline", temporaryDeadline, e)
	}
	source := ports.SaveArtifact{SourceKind: "image_task", SourceID: task}
	a, e := f.service.Save(ctx, user, source, mutation("save", 0))
	if e != nil {
		t.Fatal(e)
	}
	f.process(t)
	if a.File.ExpiresAt == nil || !a.File.ExpiresAt.Equal(deadline) {
		t.Fatal("saved image extended retention", a.File)
	}
	if _, e = application.NewImageRetentionService(f.store).Update(ctx, admin, ports.ImageRetentionPolicy{Hours: 1}); e != nil {
		t.Fatal(e)
	}
	second, e := f.service.Save(ctx, user, source, mutation("save-another", 0))
	if e != nil || second.File.ExpiresAt == nil || !second.File.ExpiresAt.Equal(deadline) {
		t.Fatal("saving/setting change refreshed deadline", second, e)
	}
	if _, e = f.pool.Exec(ctx, `UPDATE ai_workspace_files SET expires_at=now()+interval '3 days' WHERE id=$1`, a.File.ID); e == nil {
		t.Fatal("file deadline mutable")
	}
	uploaded, e := f.service.Upload(ctx, user, "uploaded.png", "image/png", assetPNG(t), mutation("upload", 0))
	if e != nil || uploaded.ExpiresAt != nil {
		t.Fatal("upload inherited generated retention", uploaded, e)
	}
	expired := uuid.NewString()
	_, e = f.pool.Exec(ctx, `INSERT INTO ai_workspace_files(id,owner_scope,tenant_id,owner_user_id,name,content_type,size_bytes,checksum,state,mutation_scope,mutation_key,fingerprint,expires_at) SELECT $1,owner_scope,tenant_id,owner_user_id,'expired.png',content_type,size_bytes,checksum,'ready',mutation_scope,'expired',fingerprint,now()-interval '1 second' FROM ai_workspace_files WHERE id=$2`, expired, a.File.ID)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.pool.Exec(ctx, `INSERT INTO ai_workspace_artifacts(file_id,owner_scope,tenant_id,owner_key,kind,source_kind,source_id,output_index) VALUES($1,'user','t1','u1','image','image_task',$2,0)`, expired, task)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.blobs.Put(ctx, expired, "original", assetPNG(t)); e != nil {
		t.Fatal(e)
	}
	if _, _, e = f.blobs.Preview(ctx, expired, assetPNG(t)); e != nil {
		t.Fatal(e)
	}
	for _, variant := range []string{"original", "preview"} {
		if _, e = f.service.Read(ctx, user, expired, variant); !errors.Is(e, aierrors.ErrNotFound) {
			t.Fatal("expired bytes accessible", variant, e)
		}
	}
	f.process(t)
	var count int
	if e = f.pool.QueryRow(ctx, `SELECT count(*) FROM ai_workspace_artifacts WHERE file_id=$1`, expired).Scan(&count); e != nil || count != 0 {
		t.Fatal("expired artifact reference survived", count, e)
	}
	if _, e = f.pool.Exec(ctx, `UPDATE ai_workspace_file_garbage SET available_at=now()-interval '1 second' WHERE file_id=$1`, expired); e != nil {
		t.Fatal(e)
	}
	f.process(t)
	for _, variant := range []string{"original", "preview"} {
		if _, e = os.Stat(filepath.Join(f.dir, "private", expired+"."+variant)); !os.IsNotExist(e) {
			t.Fatal("expired bytes survived physical cleanup", variant, e)
		}
	}
	if _, e = f.service.Read(ctx, user, uploaded.ID, "original"); e != nil {
		t.Fatal("upload incorrectly cleaned", e)
	}
}
