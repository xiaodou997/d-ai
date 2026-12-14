package postgres_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/filestore"
	"xiaodou/dai/internal/ai/workspace/adapters/local"
	"xiaodou/dai/internal/ai/workspace/adapters/media"
	"xiaodou/dai/internal/ai/workspace/adapters/postgres"
	"xiaodou/dai/internal/ai/workspace/application"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

type assetsFixture struct {
	pool    *pgxpool.Pool
	service *application.AssetService
	store   *postgres.AssetStore
	blobs   *local.AssetBlobs
	files   *filestore.Service
	dir     string
}

func assetsSetup(t *testing.T) *assetsFixture {
	t.Helper()
	pool, _ := setup(t)
	dir := t.TempDir()
	blobs, e := local.NewAssetBlobs(filepath.Join(dir, "private"))
	if e != nil {
		t.Fatal(e)
	}
	files, e := filestore.New(pool, filestore.Config{StorageDir: filepath.Join(dir, "temporary")})
	if e != nil {
		t.Fatal(e)
	}
	store := postgres.NewAssetStore(pool)
	return &assetsFixture{pool: pool, dir: dir, store: store, blobs: blobs, files: files, service: application.NewAssetService(store, blobs, media.Source{Files: files}, application.AssetLimits{})}
}
func assetPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if e := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 6))); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func (f *assetsFixture) process(t *testing.T) {
	t.Helper()
	if e := f.service.Process(t.Context()); e != nil {
		t.Fatal(e)
	}
}
func TestWorkspaceAssetsValidateOwnershipBytesAndThumbnails(t *testing.T) {
	f := assetsSetup(t)
	ctx := t.Context()
	data := assetPNG(t)
	v, e := f.service.Upload(ctx, user, "cat.png", "image/png", data, mutation("upload", 0))
	if e != nil || v.State != "pending" {
		t.Fatal(v, e)
	}
	if _, e = f.service.Read(ctx, user, v.ID, "original"); !errors.Is(e, aierrors.ErrConflict) {
		t.Fatal("unfinished bytes exposed", e)
	}
	f.process(t)
	for _, a := range []domain.Actor{peer, other, tenant, admin, super, {UserID: user.UserID, TenantID: user.TenantID, Role: domain.RoleCustomer, Delegated: true}} {
		if _, e := f.service.Read(ctx, a, v.ID, "original"); e == nil {
			t.Fatal("original leaked", a)
		}
		if _, e := f.service.Read(ctx, a, v.ID, "preview"); e == nil {
			t.Fatal("preview leaked", a)
		}
		if e := f.service.DeleteFile(ctx, a, v.ID); e == nil {
			t.Fatal("deleted private file", a)
		}
	}
	content, e := f.service.Read(ctx, user, v.ID, "original")
	if e != nil || !bytes.Equal(content.Data, data) {
		t.Fatal("bytes", e)
	}
	thumb, e := f.service.Read(ctx, user, v.ID, "preview")
	if e != nil || thumb.ContentType != "image/jpeg" {
		t.Fatal(thumb, e)
	}
	cfg, _, e := image.DecodeConfig(bytes.NewReader(thumb.Data))
	if e != nil || cfg.Width != 8 || cfg.Height != 6 {
		t.Fatal(cfg, e)
	}
	if _, e := f.pool.Exec(ctx, `UPDATE ai_workspace_files SET owner_user_id='u2' WHERE id=$1`, v.ID); e == nil {
		t.Fatal("mutable owner")
	}
	if _, e := f.pool.Exec(ctx, `UPDATE ai_workspace_files SET checksum=repeat('a',64) WHERE id=$1`, v.ID); e == nil {
		t.Fatal("mutable contents")
	}
	for _, tc := range []struct {
		name, typ string
		data      []byte
	}{{"x.svg", "image/svg+xml", []byte("<svg/>")}, {"x.png", "image/png", []byte("not an image")}, {"../x", "text/plain", []byte("x")}, {"x.txt", "text/plain", []byte{0xff}}, {"x.txt", "text/plain;charset=utf-16", []byte("x")}, {"x.txt", "text/plain", bytes.Repeat([]byte("a"), (1<<20)+1)}} {
		if _, e := f.service.Upload(ctx, user, tc.name, tc.typ, tc.data, mutation("invalid", 0)); e == nil {
			t.Fatal("accepted invalid file", tc.name, tc.typ)
		}
	}
	text, e := f.service.Upload(ctx, user, "notes.md", "text/markdown", []byte("你好世界"), mutation("text", 0))
	if e != nil {
		t.Fatal(e)
	}
	f.process(t)
	if _, e := f.service.ReadText(ctx, user, text.ID, 3); e == nil {
		t.Fatal("silently truncated context")
	}
	if value, e := f.service.ReadText(ctx, user, text.ID, 4); e != nil || value != "你好世界" {
		t.Fatal(value, e)
	}
	page, e := f.service.Files(ctx, user, ports.PageRequest{Limit: 1})
	if e != nil || len(page.Items) != 1 || page.NextCursor == "" {
		t.Fatal(page, e)
	}
	if _, e := f.service.Files(ctx, peer, ports.PageRequest{Cursor: page.NextCursor}); e == nil {
		t.Fatal("foreign cursor accepted")
	}
}
func TestWorkspaceAssetsUploadIdempotencyAndMetadataFailureRecovery(t *testing.T) {
	f := assetsSetup(t)
	ctx := t.Context()
	var wg sync.WaitGroup
	ids := make(chan string, 8)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, e := f.service.Upload(ctx, user, "x.txt", "text/plain", []byte("stable"), mutation("same", 0))
			ids <- v.ID
			errs <- e
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	var id string
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	for got := range ids {
		if id != "" && id != got {
			t.Fatal("duplicate files")
		}
		id = got
	}
	if _, e := f.service.Upload(ctx, user, "x.txt", "text/plain", []byte("changed"), mutation("same", 0)); !errors.Is(e, aierrors.ErrConflict) {
		t.Fatal("idempotency overwritten", e)
	}
	f.process(t)
	broken := &uploadedFailure{AssetStore: f.store}
	svc := application.NewAssetService(broken, f.blobs, nil, application.AssetLimits{})
	if _, e := svc.Upload(ctx, user, "recovery.txt", "text/plain", []byte("recoverable"), mutation("recover", 0)); e == nil {
		t.Fatal("expected metadata failure")
	}
	if _, e := f.pool.Exec(ctx, `UPDATE ai_workspace_files SET created_at=now()-interval '2 minutes' WHERE name='recovery.txt'`); e != nil {
		t.Fatal(e)
	}
	f.process(t)
	got, e := f.service.Upload(ctx, user, "recovery.txt", "text/plain", []byte("recoverable"), mutation("recover", 0))
	if e != nil || got.State != "ready" {
		t.Fatal("did not recover saved bytes", got, e)
	}
}

type uploadedFailure struct{ ports.AssetStore }

func (*uploadedFailure) Uploaded(context.Context, string) error {
	return errors.New("injected metadata failure")
}

func TestWorkspaceArtifactsCaptureOwnedSourceAndSurviveTaskRemovalBeforeDeadline(t *testing.T) {
	f := assetsSetup(t)
	ctx := t.Context()
	thread, message := uuid.NewString(), uuid.NewString()
	if _, e := f.pool.Exec(ctx, `INSERT INTO ai_workspace_threads(id,owner_scope,tenant_id,user_id,target_model_code) VALUES($1,'user','t1','u1','model')`, thread); e != nil {
		t.Fatal(e)
	}
	if _, e := f.pool.Exec(ctx, `INSERT INTO ai_workspace_messages(id,thread_id,role,content_text) VALUES($1,$2,'assistant','fixed answer')`, message, thread); e != nil {
		t.Fatal(e)
	}
	in := ports.SaveArtifact{SourceKind: "message", SourceID: message}
	for _, a := range []domain.Actor{peer, other, tenant, admin} {
		if _, e := f.service.Save(ctx, a, in, mutation("steal", 0)); e == nil {
			t.Fatal("saved private source", a)
		}
	}
	a, e := f.service.Save(ctx, user, in, mutation("answer", 0))
	if e != nil {
		t.Fatal(e)
	}
	f.process(t)
	if _, e := f.pool.Exec(ctx, `UPDATE ai_workspace_messages SET content_text='changed' WHERE id=$1`, message); e != nil {
		t.Fatal(e)
	}
	if same, e := f.service.Save(ctx, user, in, mutation("answer", 0)); e != nil || same.ID != a.ID {
		t.Fatal("snapshot retry changed", same, e)
	}
	c, e := f.service.Read(ctx, user, a.File.ID, "original")
	if e != nil || string(c.Data) != "fixed answer" {
		t.Fatal(c, e)
	}
	if e := f.service.DeleteFile(ctx, user, a.File.ID); !errors.Is(e, aierrors.ErrConflict) {
		t.Fatal("deleted referenced file", e)
	}
	task := uuid.NewString()
	if _, e := f.pool.Exec(ctx, `INSERT INTO ai_async_tasks(id,task_type,tenant_id,user_id,model_code,input_payload,status,expires_at) VALUES($1,'console.images.generation','t1','u1','image','{}','completed',now()+interval '1 day')`, task); e != nil {
		t.Fatal(e)
	}
	raw, e := f.files.NormalizeImageResponse(filestore.WithPrivateWebTask(ctx, task), []byte(`{"data":[{"b64_json":"`+base64.StdEncoding.EncodeToString(assetPNG(t))+`"}]}`), "url")
	if e != nil {
		t.Fatal(e)
	}
	if _, e := f.pool.Exec(ctx, `UPDATE ai_async_tasks SET result_payload=$2 WHERE id=$1`, task, raw); e != nil {
		t.Fatal(e)
	}
	var result struct {
		Data []struct {
			Ref string `json:"asset_ref"`
			URL string `json:"url"`
		}
	}
	if e := json.Unmarshal(raw, &result); e != nil {
		t.Fatal(e)
	}
	if _, e := f.files.IssueURL(ctx, result.Data[0].Ref); e == nil {
		t.Fatal("private media capability issued")
	}
	imageArtifact, e := f.service.Save(ctx, user, ports.SaveArtifact{SourceKind: "image_task", SourceID: task}, mutation("image", 0))
	if e != nil {
		t.Fatal(e)
	}
	f.process(t)
	if _, e := f.service.TaskImage(ctx, peer, task, 0, "original"); e == nil {
		t.Fatal("task image leaked")
	}
	if _, e := f.pool.Exec(ctx, `DELETE FROM ai_async_tasks WHERE id=$1`, task); e != nil {
		t.Fatal(e)
	}
	if e := os.RemoveAll(filepath.Join(f.dir, "temporary")); e != nil {
		t.Fatal(e)
	}
	if _, e := f.pool.Exec(ctx, `UPDATE ai_workspace_files SET state='failed' WHERE id=$1`, imageArtifact.File.ID); e != nil {
		t.Fatal(e)
	}
	if retry, e := f.service.Save(ctx, user, ports.SaveArtifact{SourceKind: "image_task", SourceID: task}, mutation("image", 0)); e != nil || retry.ID != imageArtifact.ID {
		t.Fatal("retry after source removal", retry, e)
	}
	f.process(t)
	c, e = f.service.Read(ctx, user, imageArtifact.File.ID, "original")
	if e != nil || !bytes.Equal(c.Data, assetPNG(t)) {
		t.Fatal("saved only expiring link", e)
	}
}

func TestWorkspaceAssetAccountDeletionQueuesPhysicalCleanup(t *testing.T) {
	f := assetsSetup(t)
	ctx := t.Context()
	v, e := f.service.Upload(ctx, user, "private.txt", "text/plain", []byte("private"), mutation("upload", 0))
	if e != nil {
		t.Fatal(e)
	}
	f.process(t)
	if _, e := f.pool.Exec(ctx, `UPDATE iam_accounts SET status='deleted' WHERE user_id='u1'`); e != nil {
		t.Fatal(e)
	}
	if _, e := f.service.Read(ctx, user, v.ID, "original"); !errors.Is(e, aierrors.ErrNotFound) {
		t.Fatal("deleted owner retained access", e)
	}
	var count int
	if e := f.pool.QueryRow(ctx, `SELECT count(*) FROM ai_workspace_file_garbage WHERE file_id=$1`, v.ID).Scan(&count); e != nil || count != 1 {
		t.Fatal("lost cleanup work", count, e)
	}
	if _, e := f.pool.Exec(ctx, `UPDATE ai_workspace_file_garbage SET available_at=now()-interval '1 second'`); e != nil {
		t.Fatal(e)
	}
	f.process(t)
	if _, e := os.Stat(filepath.Join(f.dir, "private", v.ID+".original")); !os.IsNotExist(e) {
		t.Fatal("private bytes retained", e)
	}
}

func TestWorkspaceAssetTenantDeletionQueuesBothOwnerScopes(t *testing.T) {
	f := assetsSetup(t)
	ctx := t.Context()
	var ids []string
	for _, actor := range []domain.Actor{user, tenant} {
		v, err := f.service.Upload(ctx, actor, "private.txt", "text/plain", []byte("private"), mutation("upload", 0))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, v.ID)
	}
	f.process(t)
	if _, err := f.pool.Exec(ctx, `DELETE FROM iam_accounts WHERE tenant_id='t1'; DELETE FROM iam_tenants WHERE tenant_id='t1'`); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		var queued bool
		if err := f.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ai_workspace_file_garbage WHERE file_id=$1) AND NOT EXISTS(SELECT 1 FROM ai_workspace_files WHERE id=$1)`, id).Scan(&queued); err != nil || !queued {
			t.Fatal("tenant deletion lost durable cleanup", id, queued, err)
		}
	}
}
