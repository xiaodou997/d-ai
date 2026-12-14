package postgres

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/testsupport"
	workspacepg "xiaodou/dai/internal/ai/workspace/adapters/postgres"
	workspaceapp "xiaodou/dai/internal/ai/workspace/application"
	workspacedomain "xiaodou/dai/internal/ai/workspace/domain"
	workspaceports "xiaodou/dai/internal/ai/workspace/ports"
)

func TestDebugScrubsSecretsAndInlineMedia(t *testing.T) {
	var value any
	if err := json.Unmarshal([]byte(`{"authorization":"secret-auth","apiKey":"secret-key","source":{"type":"base64","data":"media-a"},"output":[{"type":"image_generation_call","result":"media-b"}],"content":[{"inlineData":{"data":"media-c"}},{"image_url":"data:image/png;base64,media-d"}],"text":"kept sk-123456789012345678901234", "array":["data:image/png;base64,media-e"]}`), &value); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(scrubDebug(value))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"secret-auth", "secret-key", "media-a", "media-b", "media-c", "media-d", "media-e", "sk-123456789012345678901234"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("sensitive content retained: %s", secret)
		}
	}
	if !strings.Contains(string(raw), "kept") {
		t.Fatal("ordinary text lost")
	}
}

func TestDebugRequiresScopeAndRemainsOptional(t *testing.T) {
	ctx := context.Background()
	pool, cleanup, err := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup(ctx)
	store := NewRequestStore(pool, nil, nil)
	if _, err = store.StartDebug(ctx, domain.DebugSessionInput{}, "admin"); err == nil {
		t.Fatal("unscoped recording accepted")
	}
	if _, err = store.StartDebug(ctx, domain.DebugSessionInput{TenantID: "t", Hours: 25}, "admin"); err == nil {
		t.Fatal("unbounded recording accepted")
	}
	if _, err = store.StartDebug(ctx, domain.DebugSessionInput{TenantID: "t"}, "admin"); err == nil {
		t.Fatal("legacy broad filter accepted")
	}
	if _, err = pool.Exec(ctx, `INSERT INTO ai_debug_sessions(tenant_id,created_by,expires_at) VALUES('t','admin',now()+interval '1 hour')`); err != nil {
		t.Fatal(err)
	}
	req := usageCompletionRequest("debug-request", "t", "u")
	if err = store.Execute(ctx, req); err != nil {
		t.Fatal(err)
	}
	defer req.RecordLeaseStop()
	if req.CaptureBody || len(req.DiagnosticGrantIDs) > 0 {
		t.Fatal("legacy session enabled capture")
	}
	req.AuditResponseMessage = []byte(`{"text":"private sentinel"}`)
	if err = store.Log(ctx, req); err != nil {
		t.Fatal(err)
	}
	store.CaptureDebug(ctx, req)
	if _, err = store.DebugPayload(ctx, req.RequestID); err == nil {
		t.Fatal("legacy reader opened")
	}
	var n int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM ai_request_debug_payloads`).Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestDiagnosticCaptureRequiresTrustedConversationBinding(t *testing.T) {
	ctx := t.Context()
	pool, cleanup, e := testsupport.OpenAsyncTaskTestPool(ctx, testsupport.AsyncTaskPoolOptions{MaxConns: 4})
	if e != nil {
		t.Fatal(e)
	}
	defer cleanup(context.Background())
	thread := "54000000-0000-4000-8000-000000000001"
	_, e = pool.Exec(ctx, `INSERT INTO iam_tenants(tenant_id,tenant_name) VALUES('t','tenant'); INSERT INTO iam_accounts(user_id,tenant_id,username,password_hash,user_type) VALUES('u','t','owner','test',4),('admin',NULL,'admin','test',2); INSERT INTO ai_workspace_threads(id,owner_scope,tenant_id,user_id,target_model_code) VALUES('54000000-0000-4000-8000-000000000001','user','t','u','test-model');`)
	if e != nil {
		t.Fatal(e)
	}
	diagnostics := workspacepg.NewDiagnosticStore(pool)
	service := workspaceapp.NewDiagnosticService(diagnostics, nil, 0)
	owner := workspacedomain.Actor{UserID: "u", TenantID: "t", Role: workspacedomain.RoleCustomer}
	admin := workspacedomain.Actor{UserID: "admin", Role: workspacedomain.RolePlatformAdmin}
	grant, e := service.Create(ctx, owner, workspaceports.DiagnosticConsent{TargetKind: "thread", TargetID: thread, AdminID: "admin", Purpose: "排查"}, workspaceports.Mutation{IdempotencyKey: "create"})
	if e != nil {
		t.Fatal(e)
	}
	store := NewRequestStore(pool, nil, nil).WithDiagnostics(diagnostics)
	forged := usageCompletionRequest("forged", "t", "u")
	forged.ConversationID = thread
	if e = store.Execute(ctx, forged); e != nil {
		t.Fatal(e)
	}
	forged.RecordLeaseStop()
	if forged.CaptureBody {
		t.Fatal("untrusted conversation id enabled capture")
	}
	trusted := usageCompletionRequest("trusted", "t", "u")
	trusted.WorkspaceThreadID = thread
	if e = store.Execute(ctx, trusted); e != nil {
		t.Fatal(e)
	}
	defer trusted.RecordLeaseStop()
	if !trusted.CaptureBody || len(trusted.DiagnosticGrantIDs) != 1 {
		t.Fatal("authorized request not captured")
	}
	trusted.AuditResponseMessage = []byte(`{"text":"consented sentinel","access_token":"secret"}`)
	if e = store.Log(ctx, trusted); e != nil {
		t.Fatal(e)
	}
	store.CaptureDebug(ctx, trusted)
	raw, e := service.RequestPayload(ctx, admin, grant.ID, trusted.RequestID)
	if e != nil || !strings.Contains(string(raw), "consented sentinel") || strings.Contains(string(raw), "secret") {
		t.Fatal(string(raw), e)
	}
	foreign := usageCompletionRequest("foreign", "t", "other")
	foreign.WorkspaceThreadID = thread
	if e = store.Execute(ctx, foreign); e == nil {
		foreign.RecordLeaseStop()
		t.Fatal("foreign trusted binding accepted")
	}
	// Revocation between sampling and persistence must discard the new snapshot.
	running := usageCompletionRequest("running", "t", "u")
	running.WorkspaceThreadID = thread
	if e = store.Execute(ctx, running); e != nil {
		t.Fatal(e)
	}
	defer running.RecordLeaseStop()
	if _, e = service.Revoke(ctx, owner, grant.ID, workspaceports.Mutation{IdempotencyKey: "revoke", ExpectedRevision: grant.Revision}); e != nil {
		t.Fatal(e)
	}
	running.AuditResponseMessage = []byte(`{"text":"must not persist"}`)
	store.CaptureDebug(ctx, running)
	var n int
	if e = pool.QueryRow(ctx, `SELECT count(*) FROM ai_workspace_diagnostic_payloads WHERE request_id='running'`).Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
}
