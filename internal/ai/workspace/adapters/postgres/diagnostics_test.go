package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/adapters/postgres"
	"xiaodou/dai/internal/ai/workspace/application"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

func TestDiagnosticConsentLifecycleAndCapture(t *testing.T) {
	f := assetsSetup(t)
	ctx := t.Context()
	_, thread := projectText(t, f, user, "private consented conversation")
	store := postgres.NewDiagnosticStore(f.pool)
	service := application.NewDiagnosticService(store, f.blobs, 0)
	in := ports.DiagnosticConsent{TargetKind: "thread", TargetID: thread, AdminID: admin.UserID, Purpose: "排查本次响应"}
	for _, a := range []domain.Actor{tenant, peer, other, admin, super} {
		if _, e := service.Create(ctx, a, in, mutation(uuid.NewString(), 0)); e == nil {
			t.Fatal("non-owner granted", a)
		}
	}
	g, e := service.Create(ctx, user, in, mutation("diagnostic", 0))
	if e != nil {
		t.Fatal(e)
	}
	if !g.Active || g.Minutes != 30 {
		t.Fatal(g)
	}
	for _, a := range []domain.Actor{super, tenant, peer, user} {
		if _, e := service.Content(ctx, a, g.ID); e == nil {
			t.Fatal("ungranted reader", a)
		}
	}
	body, e := service.Content(ctx, admin, g.ID)
	if e != nil || !strings.Contains(string(body.Content), "private consented") {
		t.Fatal(body, e)
	}
	request := uuid.NewString()
	if _, e = f.pool.Exec(ctx, `INSERT INTO ai_request_keys(request_id,tenant_id,user_id,workspace_thread_id,epoch,lease_until) VALUES($1,$2,$3,$4,gen_random_uuid(),now()+interval '3 minutes')`, request, user.TenantID, user.UserID, thread); e != nil {
		t.Fatal(e)
	}
	ids, e := store.CaptureGrants(ctx, request)
	if e != nil || len(ids) != 1 {
		t.Fatal(ids, e)
	}
	if e = store.Capture(ctx, request, ids, []byte(`{"request":{"messages":[{"role":"system","content":"hidden instructions"},{"role":"user","content":"private prompt"}],"api_key":"secret key","image_url":"https://private-capability"},"response":{"text":"answer"}}`)); e != nil {
		t.Fatal(e)
	}
	raw, e := service.RequestPayload(ctx, admin, g.ID, request)
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(raw), "private prompt") || strings.Contains(string(raw), "hidden instructions") || strings.Contains(string(raw), "secret key") || strings.Contains(string(raw), "private-capability") {
		t.Fatal(string(raw))
	}
	late, e := service.Create(ctx, user, in, mutation("late", 0))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = service.RequestPayload(ctx, admin, late.ID, request); !errors.Is(e, aierrors.ErrNotFound) {
		t.Fatal("retroactive capture access", e)
	}
	revoked, e := service.Revoke(ctx, user, g.ID, mutation("revoke", g.Revision))
	if e != nil || revoked.Active {
		t.Fatal(revoked, e)
	}
	if _, e = service.RequestPayload(ctx, admin, g.ID, request); !errors.Is(e, aierrors.ErrNotFound) {
		t.Fatal("revoked read", e)
	}
	if e = store.Capture(ctx, request, ids, []byte(`{"response":"late body"}`)); e != nil {
		t.Fatal(e)
	}
	events, e := service.Events(ctx, user, ports.PageRequest{})
	if e != nil {
		t.Fatal(e)
	}
	audit, _ := json.Marshal(events)
	if strings.Contains(string(audit), "private") || strings.Contains(string(audit), "排查") {
		t.Fatal("body copied to audit", string(audit))
	}
	if len(events.Items) < 6 {
		t.Fatal("missing audit", string(audit))
	}
	grants, e := service.Grants(ctx, super, ports.PageRequest{})
	if e != nil || len(grants.Items) != 0 {
		t.Fatal("superadmin inherited grants", grants, e)
	}
	if _, e = f.pool.Exec(ctx, `UPDATE ai_workspace_threads SET status='deleted' WHERE id=$1`, thread); e != nil {
		t.Fatal(e)
	}
	if _, e = f.pool.Exec(ctx, `UPDATE ai_workspace_threads SET status='active' WHERE id=$1`, thread); e != nil {
		t.Fatal(e)
	}
	if _, e = service.Content(ctx, admin, late.ID); !errors.Is(e, aierrors.ErrNotFound) {
		t.Fatal("restore revived consent", e)
	}
}

func TestDiagnosticImageDeadlineAndFileBinding(t *testing.T) {
	f := assetsSetup(t)
	ctx := t.Context()
	deadline := time.Now().Add(20 * time.Minute)
	artifact := projectImage(t, f, deadline)
	service := application.NewDiagnosticService(postgres.NewDiagnosticStore(f.pool), f.blobs, 0)
	g, e := service.Create(ctx, user, ports.DiagnosticConsent{TargetKind: "artifact", TargetID: artifact.ID, AdminID: admin.UserID, Purpose: "核对图片", Minutes: 60}, mutation("image-consent", 0))
	if e != nil {
		t.Fatal(e)
	}
	if g.ExpiresAt.After(deadline) {
		t.Fatal("grant extended image lifetime", g.ExpiresAt)
	}
	body, e := service.Content(ctx, admin, g.ID)
	if e != nil || body.File == nil {
		t.Fatal(body, e)
	}
	if _, e = service.ReadFile(ctx, admin, g.ID, uuid.NewString(), "original"); !errors.Is(e, aierrors.ErrNotFound) {
		t.Fatal("wrong file", e)
	}
	if _, e = service.ReadFile(ctx, admin, g.ID, body.File.ID, "original"); e != nil {
		t.Fatal(e)
	}
	if e = f.service.DeleteArtifact(ctx, user, artifact.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = service.Content(ctx, admin, g.ID); !errors.Is(e, aierrors.ErrNotFound) {
		t.Fatal("deleted file", e)
	}
}

type revokeDiagnosticBlobs struct {
	ports.AssetBlobs
	before func()
}

func (b revokeDiagnosticBlobs) Read(ctx context.Context, id, variant string, max int64) ([]byte, error) {
	raw, e := b.AssetBlobs.Read(ctx, id, variant, max)
	b.before()
	return raw, e
}
func TestDiagnosticReadFailsClosedAfterIOAndOnAuditFailure(t *testing.T) {
	f := assetsSetup(t)
	ctx := t.Context()
	artifact, _ := projectText(t, f, user, "private text")
	store := postgres.NewDiagnosticStore(f.pool)
	service := application.NewDiagnosticService(store, f.blobs, 0)
	in := ports.DiagnosticConsent{TargetKind: "artifact", TargetID: artifact.ID, AdminID: admin.UserID, Purpose: "排查"}
	g, e := service.Create(ctx, user, in, mutation("consent", 0))
	if e != nil {
		t.Fatal(e)
	}
	wrapped := revokeDiagnosticBlobs{AssetBlobs: f.blobs, before: func() {
		if _, e := service.Revoke(ctx, user, g.ID, mutation("revoke", g.Revision)); e != nil {
			t.Fatal(e)
		}
	}}
	reader := application.NewDiagnosticService(store, wrapped, 0)
	if _, e = reader.ReadFile(ctx, admin, g.ID, artifact.File.ID, "original"); !errors.Is(e, aierrors.ErrNotFound) {
		t.Fatal("bytes returned after revocation", e)
	}
	g, e = service.Create(ctx, user, in, mutation("second", 0))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.pool.Exec(ctx, `CREATE FUNCTION fail_content_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'audit unavailable'; END $$; CREATE TRIGGER reject_content_audit BEFORE INSERT ON ai_workspace_content_access_events FOR EACH ROW EXECUTE FUNCTION fail_content_audit();`); e != nil {
		t.Fatal(e)
	}
	if _, e = service.Content(ctx, admin, g.ID); e == nil {
		t.Fatal("body returned without audit")
	}
}
func TestDiagnosticDisabledAccountsExpiryAndPurge(t *testing.T) {
	f := assetsSetup(t)
	ctx := t.Context()
	_, thread := projectText(t, f, user, "private")
	store := postgres.NewDiagnosticStore(f.pool)
	service := application.NewDiagnosticService(store, f.blobs, 0)
	in := ports.DiagnosticConsent{TargetKind: "thread", TargetID: thread, AdminID: admin.UserID, Purpose: "排查"}
	g, e := service.Create(ctx, user, in, mutation("consent", 0))
	if e != nil {
		t.Fatal(e)
	}
	for _, who := range []string{user.UserID, admin.UserID} {
		if _, e = f.pool.Exec(ctx, `UPDATE iam_accounts SET status='disabled' WHERE user_id=$1`, who); e != nil {
			t.Fatal(e)
		}
		if _, e = service.Content(ctx, admin, g.ID); e == nil {
			t.Fatal("disabled account retained access", who)
		}
		if _, e = f.pool.Exec(ctx, `UPDATE iam_accounts SET status='active' WHERE user_id=$1`, who); e != nil {
			t.Fatal(e)
		}
	}
	var expired string
	if e = f.pool.QueryRow(ctx, `INSERT INTO ai_workspace_diagnostic_grants(owner_scope,tenant_id,owner_user_id,created_by,grantee_admin_id,target_kind,target_id,purpose,created_at,expires_at) VALUES('user','t1','u1','u1','admin','thread',$1,'expired',now()-interval '2 hours',now()-interval '1 hour') RETURNING id::text`, thread).Scan(&expired); e != nil {
		t.Fatal(e)
	}
	if _, e = service.Content(ctx, admin, expired); !errors.Is(e, aierrors.ErrNotFound) {
		t.Fatal("expired read", e)
	}
	if _, e = f.pool.Exec(ctx, `INSERT INTO ai_workspace_diagnostic_payloads(request_id,owner_scope,tenant_id,owner_user_id,content_gzip,created_at) VALUES('purge','user','t1','u1','old',now()-interval '2 hours')`); e != nil {
		t.Fatal(e)
	}
	if e = f.store.Purge(ctx); e != nil {
		t.Fatal(e)
	}
	var n int
	if e = f.pool.QueryRow(ctx, `SELECT count(*) FROM ai_workspace_diagnostic_payloads`).Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
}

func TestDiagnosticTaskConsentCannotTraverseOwnerOrTask(t *testing.T) {
	f := assetsSetup(t)
	ctx := t.Context()
	id := uuid.NewString()
	request := uuid.NewString()
	if _, e := f.pool.Exec(ctx, `INSERT INTO ai_async_tasks(id,task_type,tenant_id,user_id,model_code,input_payload,result_payload,request_id) VALUES($1,'chat.completions','t1','u1','model','{"prompt":"task private text","instructions":"hidden assistant","image_url":"https://private-image"}','{"text":"answer"}',$2)`, id, request); e != nil {
		t.Fatal(e)
	}
	store := postgres.NewDiagnosticStore(f.pool)
	service := application.NewDiagnosticService(store, f.blobs, 0)
	in := ports.DiagnosticConsent{TargetKind: "task", TargetID: id, AdminID: admin.UserID, Purpose: "排查任务"}
	if _, e := service.Create(ctx, tenant, in, mutation("tenant", 0)); !errors.Is(e, aierrors.ErrNotFound) {
		t.Fatal("tenant granted private task", e)
	}
	g, e := service.Create(ctx, user, in, mutation("owner", 0))
	if e != nil {
		t.Fatal(e)
	}
	body, e := service.Content(ctx, admin, g.ID)
	if e != nil || !strings.Contains(string(body.Content), "task private text") || strings.Contains(string(body.Content), "hidden assistant") || strings.Contains(string(body.Content), "private-image") {
		t.Fatal(body, e)
	}
	if _, e = f.pool.Exec(ctx, `INSERT INTO ai_request_keys(request_id,epoch,tenant_id,user_id,lease_until) VALUES($1,gen_random_uuid(),'t1','u1',now()+interval '3 minutes')`, request); e != nil {
		t.Fatal(e)
	}
	ids, e := store.CaptureGrants(ctx, request)
	if e != nil || len(ids) != 1 || ids[0] != g.ID {
		t.Fatal(ids, e)
	}
	if _, e = f.pool.Exec(ctx, `DELETE FROM ai_async_tasks WHERE id=$1`, id); e != nil {
		t.Fatal(e)
	}
	if _, e = service.Content(ctx, admin, g.ID); !errors.Is(e, aierrors.ErrNotFound) {
		t.Fatal("deleted task readable", e)
	}
}
