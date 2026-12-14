package postgres_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/adapters/postgres"
	"xiaodou/dai/internal/ai/workspace/application"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

func projectService(f *assetsFixture) *application.ProjectService {
	return application.NewProjectService(postgres.NewProjectStore(f.pool), f.blobs, application.AssetLimits{})
}
func projectTestKey(title string) string {
	sum := sha256.Sum256([]byte(title))
	return hex.EncodeToString(sum[:])
}
func newProject(t *testing.T, s *application.ProjectService, a domain.Actor, title string) ports.ProjectSummary {
	t.Helper()
	p, e := s.CreateProject(t.Context(), a, ports.CreateProject{Title: title}, mutation(projectTestKey(title), 0))
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func projectText(t *testing.T, f *assetsFixture, a domain.Actor, text string) (ports.ArtifactView, string) {
	t.Helper()
	ctx := t.Context()
	thread, message := uuid.NewString(), uuid.NewString()
	if _, e := f.pool.Exec(ctx, `INSERT INTO ai_workspace_threads(id,owner_scope,tenant_id,user_id,target_model_code) VALUES($1,'user',$2,$3,'model')`, thread, a.TenantID, a.UserID); e != nil {
		t.Fatal(e)
	}
	if _, e := f.pool.Exec(ctx, `INSERT INTO ai_workspace_messages(id,thread_id,role,content_text) VALUES($1,$2,'assistant',$3)`, message, thread, text); e != nil {
		t.Fatal(e)
	}
	v, e := f.service.Save(ctx, a, ports.SaveArtifact{SourceKind: "message", SourceID: message}, mutation(message, 0))
	if e != nil {
		t.Fatal(e)
	}
	f.process(t)
	return v, thread
}
func projectImage(t *testing.T, f *assetsFixture, deadline time.Time) ports.ArtifactView {
	t.Helper()
	data := assetPNG(t)
	sum := sha256.Sum256(data)
	r, e := f.store.Reserve(t.Context(), user, ports.AssetReservation{Name: "private-cat.png", ContentType: "image/png", Bytes: int64(len(data)), Checksum: hex.EncodeToString(sum[:]), Scope: uuid.NewString(), Key: "image", Fingerprint: "test", Source: &ports.SaveArtifact{SourceKind: "image_task", SourceID: uuid.NewString()}, ExpiresAt: &deadline})
	if e != nil {
		t.Fatal(e)
	}
	if e = f.blobs.Put(t.Context(), r.ID, "original", data); e != nil {
		t.Fatal(e)
	}
	if e = f.store.Uploaded(t.Context(), r.ID); e != nil {
		t.Fatal(e)
	}
	f.process(t)
	v, e := f.store.ArtifactForFile(t.Context(), user, r.ID)
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func linkProject(t *testing.T, s *application.ProjectService, p ports.ProjectSummary, kind, id string) ports.ProjectSummary {
	t.Helper()
	v, e := s.LinkProject(t.Context(), user, p.ID, ports.ProjectReference{Kind: kind, ResourceID: id}, false, mutation(uuid.NewString(), p.Revision))
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func shareArtifact(t *testing.T, s *application.ProjectService, artifact, project string) ports.ArtifactGrantView {
	t.Helper()
	v, e := s.Share(t.Context(), user, ports.ShareArtifact{ArtifactID: artifact, ProjectID: project, RecipientUserID: peer.UserID, ExpiresInDays: 7}, mutation(uuid.NewString(), 0))
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func denyShare(t *testing.T, s *application.ProjectService, a domain.Actor, g ports.ArtifactGrantView, file string) {
	t.Helper()
	if _, e := s.SharedArtifact(t.Context(), a, g.ID); e == nil {
		t.Fatal("shared metadata accessible")
	}
	for _, variant := range []string{"original", "preview"} {
		if _, e := s.ReadShared(t.Context(), a, g.ID, file, variant); e == nil {
			t.Fatal("shared bytes accessible", variant)
		}
	}
}

func TestWorkspaceProjectsLifecycleIsolationAndConcurrentRevision(t *testing.T) {
	f := assetsSetup(t)
	s := projectService(f)
	ctx := t.Context()
	p := newProject(t, s, user, "个人项目")
	retry, e := s.CreateProject(ctx, user, ports.CreateProject{Title: p.Title}, mutation(projectTestKey(p.Title), 0))
	if e != nil || retry.ID != p.ID {
		t.Fatal(retry, e)
	}
	if _, e = s.CreateProject(ctx, user, ports.CreateProject{Title: "changed"}, mutation(projectTestKey(p.Title), 0)); !errors.Is(e, aierrors.ErrConflict) {
		t.Fatal(e)
	}
	for _, a := range []domain.Actor{tenant, admin, super, {UserID: user.UserID, TenantID: user.TenantID, Role: domain.RoleCustomer, Delegated: true}} {
		if _, e = s.CreateProject(ctx, a, ports.CreateProject{Title: "bad"}, mutation("bad", 0)); !errors.Is(e, aierrors.ErrForbidden) {
			t.Fatal(a, e)
		}
	}
	for _, a := range []domain.Actor{peer, other, tenant, admin, super} {
		if _, e = s.Project(ctx, a, p.ID); e == nil {
			t.Fatal("private project leaked", a)
		}
		if _, e = s.RenameProject(ctx, a, p.ID, ports.CreateProject{Title: "stolen"}, mutation("steal", 1)); e == nil {
			t.Fatal("private project changed", a)
		}
	}
	var wg sync.WaitGroup
	var winners atomic.Int32
	for n := 0; n < 8; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, e := s.RenameProject(ctx, user, p.ID, ports.CreateProject{Title: "renamed"}, mutation(uuid.NewString(), p.Revision))
			if e == nil {
				winners.Add(1)
			} else if !errors.Is(e, aierrors.ErrConflict) {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatal("revision race", winners.Load())
	}
	p, e = s.Project(ctx, user, p.ID)
	if e != nil {
		t.Fatal(e)
	}
	p2 := newProject(t, s, user, "另一个项目")
	first, e := s.Projects(ctx, user, "active", ports.PageRequest{Limit: 1})
	if e != nil || len(first.Items) != 1 || first.NextCursor == "" {
		t.Fatal(first, e)
	}
	if _, e = s.Projects(ctx, peer, "active", ports.PageRequest{Cursor: first.NextCursor}); e == nil {
		t.Fatal("foreign cursor accepted")
	}
	second, e := s.Projects(ctx, user, "active", ports.PageRequest{Limit: 1, Cursor: first.NextCursor})
	if e != nil || len(second.Items) != 1 || second.Items[0].ID == first.Items[0].ID {
		t.Fatal(second, e)
	}
	art, thread := projectText(t, f, user, "selected answer")
	foreign, _ := projectText(t, f, peer, "private peer answer")
	upload, e := f.service.Upload(ctx, user, "references.txt", "text/plain", []byte("independent material"), mutation("upload", 0))
	if e != nil {
		t.Fatal(e)
	}
	f.process(t)
	for _, ref := range []ports.ProjectReference{{Kind: "thread", ResourceID: thread}, {Kind: "artifact", ResourceID: art.ID}, {Kind: "file", ResourceID: upload.ID}} {
		p = linkProject(t, s, p, ref.Kind, ref.ResourceID)
	}
	p2 = linkProject(t, s, p2, "file", upload.ID)
	if _, e = s.LinkProject(ctx, user, p.ID, ports.ProjectReference{Kind: "artifact", ResourceID: foreign.ID}, false, mutation("foreign", p.Revision)); !errors.Is(e, aierrors.ErrNotFound) {
		t.Fatal(e)
	}
	if _, e = f.pool.Exec(ctx, `INSERT INTO ai_workspace_project_items(project_id,tenant_id,user_id,artifact_id) VALUES($1,'t1','u1',$2)`, p.ID, foreign.ID); e == nil {
		t.Fatal("database permits foreign reference")
	}
	items, e := s.ProjectItems(ctx, user, p.ID, ports.PageRequest{})
	if e != nil || len(items.Items) != 3 {
		t.Fatal(items, e)
	}
	if e = f.service.DeleteFile(ctx, user, upload.ID); !errors.Is(e, aierrors.ErrConflict) {
		t.Fatal("deleted linked material", e)
	}
	g := shareArtifact(t, s, art.ID, p.ID)
	p, e = s.SetProjectState(ctx, user, p.ID, "archived", mutation("archive", p.Revision))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.SharedArtifact(ctx, peer, g.ID); e != nil {
		t.Fatal("archive revoked readable artifact", e)
	}
	p, e = s.SetProjectState(ctx, user, p.ID, "deleted", mutation("delete", p.Revision))
	if e != nil {
		t.Fatal(e)
	}
	denyShare(t, s, peer, g, art.File.ID)
	if _, e = f.service.Read(ctx, user, upload.ID, "original"); e != nil {
		t.Fatal("project delete removed bytes", e)
	}
	if e = s.Restore(ctx, user, "project", p.ID, mutation("restore", p.Revision)); e != nil {
		t.Fatal(e)
	}
	denyShare(t, s, peer, g, art.File.ID)
	items, e = s.ProjectItems(ctx, user, p.ID, ports.PageRequest{})
	if e != nil || len(items.Items) != 3 {
		t.Fatal("restore associations", items, e)
	}
	p, e = s.Project(ctx, user, p.ID)
	if e != nil {
		t.Fatal(e)
	}
	g = shareArtifact(t, s, art.ID, p.ID)
	p, e = s.LinkProject(ctx, user, p.ID, ports.ProjectReference{Kind: "artifact", ResourceID: art.ID}, true, mutation("unlink", p.Revision))
	if e != nil {
		t.Fatal(e)
	}
	p = linkProject(t, s, p, "artifact", art.ID)
	denyShare(t, s, peer, g, art.File.ID)
	// Hard purge only removes this project's associations, leaving another project intact.
	p, e = s.SetProjectState(ctx, user, p.ID, "deleted", mutation("delete-again", p.Revision))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.pool.Exec(ctx, `UPDATE ai_workspace_projects SET deleted_at=now()-interval '31 days' WHERE id=$1`, p.ID); e != nil {
		t.Fatal(e)
	}
	if e = s.Restore(ctx, user, "project", p.ID, mutation("too-late", p.Revision)); e == nil {
		t.Fatal("restored after 30 days")
	}
	f.process(t)
	if _, e = f.service.Read(ctx, user, upload.ID, "original"); e != nil {
		t.Fatal("purge removed other project's material", e)
	}
	if _, e = s.ProjectItems(ctx, user, p2.ID, ports.PageRequest{}); e != nil {
		t.Fatal(e)
	}
}

func TestWorkspaceArtifactSharingProjectsOnlyExposeSelectedImmutableBytes(t *testing.T) {
	f := assetsSetup(t)
	s := projectService(f)
	ctx := t.Context()
	art, _ := projectText(t, f, user, "selected answer")
	unselected, _ := projectText(t, f, user, "never share this version")
	in := ports.ShareArtifact{ArtifactID: art.ID, RecipientUserID: peer.UserID, ExpiresInDays: 7}
	preview, e := s.PreviewShare(ctx, user, in)
	if e != nil || preview.Artifact.Text != "selected answer" || preview.Notice == "" {
		t.Fatal(preview, e)
	}
	g, e := s.Share(ctx, user, in, mutation("share", 0))
	if e != nil {
		t.Fatal(e)
	}
	again, e := s.Share(ctx, user, in, mutation("share", 0))
	if e != nil || again.ID != g.ID {
		t.Fatal(again, e)
	}
	var shares sync.WaitGroup
	for n := 0; n < 8; n++ {
		shares.Add(1)
		go func() {
			defer shares.Done()
			retry, err := s.Share(ctx, user, in, mutation("share", 0))
			if err != nil || retry.ID != g.ID {
				t.Error("concurrent share replay", retry, err)
			}
		}()
	}
	shares.Wait()
	changed := in
	changed.ExpiresInDays = 30
	if _, err := s.Share(ctx, user, changed, mutation("share", 0)); !errors.Is(err, aierrors.ErrConflict) {
		t.Fatal("changed share replay", err)
	}
	got, e := s.SharedArtifact(ctx, peer, g.ID)
	if e != nil || got.Text != "selected answer" || len(got.Attachments) != 1 {
		t.Fatal(got, e)
	}
	raw, _ := json.Marshal(got)
	for _, secret := range []string{art.SourceID, art.ID, "source_id", "source_kind", "checksum", "filename", "owner", "selected answer never", unselected.ID} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("private provenance leaked", secret, string(raw))
		}
	}
	metadata, e := s.Shared(ctx, peer, ports.PageRequest{})
	if e != nil || len(metadata.Items) != 1 || metadata.Items[0].Text != "" {
		t.Fatal(metadata, e)
	}
	for _, a := range []domain.Actor{user, other, tenant, admin, super} {
		denyShare(t, s, a, g, art.File.ID)
	}
	if _, e = s.ReadShared(ctx, peer, g.ID, unselected.File.ID, "original"); !errors.Is(e, aierrors.ErrNotFound) {
		t.Fatal("wrong attachment", e)
	}
	if _, e = f.service.File(ctx, peer, art.File.ID); e == nil {
		t.Fatal("share expanded owner file route")
	}
	if _, e = s.Share(ctx, peer, ports.ShareArtifact{ArtifactID: art.ID, RecipientUserID: user.UserID, ExpiresInDays: 1}, mutation("reshare", 0)); e == nil {
		t.Fatal("recipient re-shared")
	}
	for _, receiver := range []string{other.UserID, tenant.UserID, admin.UserID, "missing"} {
		bad := in
		bad.RecipientUserID = receiver
		if _, e = s.Share(ctx, user, bad, mutation(uuid.NewString(), 0)); e == nil {
			t.Fatal("invalid receiver", receiver)
		}
	}
	for _, column := range []string{"status", "credential_state"} {
		disabled := "disabled"
		if column == "credential_state" {
			disabled = "pending_activation"
		}
		if _, e = f.pool.Exec(ctx, `UPDATE iam_accounts SET `+column+`=$1 WHERE user_id='u2'`, disabled); e != nil {
			t.Fatal(e)
		}
		denyShare(t, s, peer, g, art.File.ID)
		if _, e = f.pool.Exec(ctx, `UPDATE iam_accounts SET `+column+`='active' WHERE user_id='u2'`); e != nil {
			t.Fatal(e)
		}
	}
	// A revoke during the physical read must suppress those bytes too.
	interceptor := &sharingReadHook{AssetBlobs: f.blobs, after: func() {
		if _, err := s.RevokeShare(ctx, user, g.ID, mutation("revoke", g.Revision)); err != nil {
			t.Error(err)
		}
	}}
	guarded := application.NewProjectService(postgres.NewProjectStore(f.pool), interceptor, application.AssetLimits{})
	if _, e = guarded.ReadShared(ctx, peer, g.ID, art.File.ID, "original"); e == nil {
		t.Fatal("revoke during read leaked bytes")
	}
	denyShare(t, s, peer, g, art.File.ID)
	g = shareArtifact(t, s, art.ID, "")
	if e = f.service.DeleteArtifact(ctx, user, art.ID); e != nil {
		t.Fatal(e)
	}
	denyShare(t, s, peer, g, art.File.ID)
	trash, e := s.Trash(ctx, user, ports.PageRequest{})
	if e != nil || len(trash.Items) != 1 || trash.Items[0].Kind != "artifact" {
		t.Fatal(trash, e)
	}
	if e = s.Restore(ctx, user, "artifact", art.ID, mutation("restore", 0)); e != nil {
		t.Fatal(e)
	}
	denyShare(t, s, peer, g, art.File.ID)
	// Expired grants disappear before pagination and cannot be renewed by UPDATE.
	expiredID := uuid.NewString()
	_, e = f.pool.Exec(ctx, `INSERT INTO ai_workspace_artifact_grants(id,artifact_id,file_id,tenant_id,grantor_user_id,grantee_user_id,created_at,expires_at) VALUES($1,$2,$3,'t1','u1','u2',now()-interval '2 days',now()-interval '1 day')`, expiredID, art.ID, art.File.ID)
	if e != nil {
		t.Fatal(e)
	}
	denyShare(t, s, peer, ports.ArtifactGrantView{ID: expiredID}, art.File.ID)
	if _, e = f.pool.Exec(ctx, `UPDATE ai_workspace_artifact_grants SET expires_at=now()+interval '1 day' WHERE id=$1`, expiredID); e == nil {
		t.Fatal("grant mutation bypass")
	}
	g = shareArtifact(t, s, art.ID, "")
	if _, e = f.pool.Exec(ctx, `UPDATE iam_accounts SET status='deleted' WHERE user_id='u1'`); e != nil {
		t.Fatal(e)
	}
	denyShare(t, s, peer, g, art.File.ID)
	var n int
	if e = f.pool.QueryRow(ctx, `SELECT count(*) FROM ai_workspace_artifact_grants`).Scan(&n); e != nil || n != 0 {
		t.Fatal("deleted owner grants retained", n, e)
	}
}

type sharingReadHook struct {
	ports.AssetBlobs
	after func()
}

func (s *sharingReadHook) Read(ctx context.Context, id, variant string, max int64) ([]byte, error) {
	b, e := s.AssetBlobs.Read(ctx, id, variant, max)
	s.after()
	return b, e
}

func TestWorkspaceProjectsImageExpiryOverridesSharesAndTrash(t *testing.T) {
	f := assetsSetup(t)
	s := projectService(f)
	ctx := t.Context()
	p := newProject(t, s, user, "图片项目")
	deadline := time.Now().UTC().Add(3 * time.Second).Truncate(time.Microsecond)
	art := projectImage(t, f, deadline)
	p = linkProject(t, s, p, "artifact", art.ID)
	p = linkProject(t, s, p, "file", art.File.ID)
	g := shareArtifact(t, s, art.ID, p.ID)
	if !g.ExpiresAt.Equal(deadline) {
		t.Fatal("share extended deadline", g.ExpiresAt, deadline)
	}
	if _, e := s.ReadShared(ctx, peer, g.ID, art.File.ID, "preview"); e != nil {
		t.Fatal(e)
	}
	if _, e := f.pool.Exec(ctx, `INSERT INTO ai_workspace_artifact_grants(artifact_id,file_id,tenant_id,grantor_user_id,grantee_user_id,expires_at) VALUES($1,$2,'t1','u1','u2',now()+interval '1 day')`, art.ID, art.File.ID); e == nil {
		t.Fatal("database bypassed image deadline")
	}
	trashed := projectImage(t, f, deadline)
	if e := f.service.DeleteArtifact(ctx, user, trashed.ID); e != nil {
		t.Fatal(e)
	}
	trash, e := s.Trash(ctx, user, ports.PageRequest{})
	if e != nil || len(trash.Items) != 1 || !trash.Items[0].PurgeAt.Equal(deadline) {
		t.Fatal(trash, e)
	}
	time.Sleep(time.Until(deadline) + 20*time.Millisecond)
	denyShare(t, s, peer, g, art.File.ID)
	if e = s.Restore(ctx, user, "artifact", trashed.ID, mutation("expired-restore", 0)); e == nil {
		t.Fatal("restored expired image")
	}
	if _, e = s.Share(ctx, user, ports.ShareArtifact{ArtifactID: art.ID, RecipientUserID: peer.UserID, ExpiresInDays: 30}, mutation("expired-share", 0)); e == nil {
		t.Fatal("shared expired image")
	}
	f.process(t)
	var n int
	if e = f.pool.QueryRow(ctx, `SELECT count(*) FROM ai_workspace_files WHERE id=$1`, art.File.ID).Scan(&n); e != nil || n != 0 {
		t.Fatal("project reference prevented expiry", n, e)
	}
	if _, e = f.pool.Exec(ctx, `UPDATE ai_workspace_file_garbage SET available_at=now()-interval '1 second'`); e != nil {
		t.Fatal(e)
	}
	f.process(t)
	if _, e = f.blobs.Read(ctx, art.File.ID, "original", 1<<20); e == nil {
		t.Fatal("physical original retained")
	}
	if _, e = f.blobs.Read(ctx, art.File.ID, "preview", 1<<20); e == nil {
		t.Fatal("physical thumbnail retained")
	}
}

func TestWorkspaceProjectsArtifactPurgePreservesDirectlyReferencedMaterial(t *testing.T) {
	f := assetsSetup(t)
	s := projectService(f)
	ctx := t.Context()
	art, _ := projectText(t, f, user, "keep material")
	p := newProject(t, s, user, "资料项目")
	p = linkProject(t, s, p, "file", art.File.ID)
	if e := f.service.DeleteArtifact(ctx, user, art.ID); e != nil {
		t.Fatal(e)
	}
	if _, e := f.pool.Exec(ctx, `UPDATE ai_workspace_artifacts SET deleted_at=now()-interval '31 days' WHERE id=$1`, art.ID); e != nil {
		t.Fatal(e)
	}
	f.process(t)
	if _, e := f.service.Read(ctx, user, art.File.ID, "original"); e != nil {
		t.Fatal("artifact purge removed referenced bytes", e)
	}
	p, e := s.LinkProject(ctx, user, p.ID, ports.ProjectReference{Kind: "file", ResourceID: art.File.ID}, true, mutation("unlink", p.Revision))
	if e != nil {
		t.Fatal(p, e)
	}
	if e = f.service.DeleteFile(ctx, user, art.File.ID); e != nil {
		t.Fatal(e)
	}
	if e = s.Restore(ctx, user, "file", art.File.ID, mutation("restore", 0)); e != nil {
		t.Fatal(e)
	}
	if _, e = f.service.Read(ctx, user, art.File.ID, "original"); e != nil {
		t.Fatal(e)
	}
}
