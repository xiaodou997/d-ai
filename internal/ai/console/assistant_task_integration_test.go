package console

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
	legacyPG "xiaodou/dai/internal/ai/adapters/postgres"
	"xiaodou/dai/internal/ai/asynctask"
	"xiaodou/dai/internal/ai/core/identity"
	coreruntime "xiaodou/dai/internal/ai/core/runtime"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/gateway"
	"xiaodou/dai/internal/ai/serving"
	"xiaodou/dai/internal/ai/workspace"
	workspacePG "xiaodou/dai/internal/ai/workspace/adapters/postgres"
	workspaceapp "xiaodou/dai/internal/ai/workspace/application"
	workspacedomain "xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
	"xiaodou/dai/internal/auth"
	"xiaodou/dai/internal/dbtest"
)

const assistantTestGroup = "50000000-0000-4000-8000-000000000001"

type assistantTestCatalog struct{ blocked atomic.Bool }

func (c *assistantTestCatalog) ListChatModels(context.Context, workspace.Owner) ([]workspace.ChatModel, error) {
	if c.blocked.Load() {
		return nil, nil
	}
	return []workspace.ChatModel{{GroupID: assistantTestGroup, ModelCode: "default-model", DefaultProtocol: "openai_chat"}, {GroupID: assistantTestGroup, ModelCode: "preferred-model", DefaultProtocol: "openai_chat"}}, nil
}

type assistantTestAdmission struct{ calls atomic.Int32 }

func (a *assistantTestAdmission) Admit(_ context.Context, in serving.AdmissionInput) error {
	a.calls.Add(1)
	if in.Subject.ForcedGroupID != assistantTestGroup {
		return errors.New("group was not fixed")
	}
	return nil
}

type assistantTestReplayer struct {
	mu          sync.Mutex
	inputs      []gateway.ReplayInput
	block       chan struct{}
	entered     chan struct{}
	progress    bool
	beforeCheck func()
}

func (*assistantTestReplayer) ExecuteRuntime(http.ResponseWriter, *http.Request, domain.CapabilityType, gateway.RuntimeOverride, *identity.Subject, bool) coreruntime.Result {
	panic("assistant sessions must not use the legacy runtime endpoint")
}

func (r *assistantTestReplayer) Replay(ctx context.Context, in gateway.ReplayInput) gateway.ReplayResult {
	if r.beforeCheck != nil {
		r.beforeCheck()
	}
	if err := in.BeforeAttempt(ctx); err != nil {
		return gateway.ReplayResult{StatusCode: 403}
	}
	r.mu.Lock()
	r.inputs = append(r.inputs, in)
	number := len(r.inputs)
	r.mu.Unlock()
	text := fmt.Sprintf("reply-%d", number)
	raw := []byte(fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\ndata: [DONE]\n\n", text))
	if r.progress {
		time.Sleep(550 * time.Millisecond)
	}
	if in.OnChunk != nil {
		in.OnChunk(raw)
	}
	if r.entered != nil {
		select {
		case r.entered <- struct{}{}:
		default:
		}
	}
	if r.block != nil {
		select {
		case <-r.block:
		case <-ctx.Done():
			return gateway.ReplayResult{Request: &coreruntime.Result{RequestID: in.RequestID, RequestStatus: "failed", CallerChargeMicro: 17}, Body: raw, StatusCode: 499}
		}
	}
	return gateway.ReplayResult{Request: &coreruntime.Result{RequestID: in.RequestID, RequestStatus: "success", CallerChargeMicro: 23}, Body: raw, StatusCode: 200}
}
func (r *assistantTestReplayer) count() int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.inputs) }
func (r *assistantTestReplayer) input(index int) gateway.ReplayInput {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.inputs[index]
}

type assistantFixture struct {
	pool        *pgxpool.Pool
	service     *workspaceapp.AssistantService
	runtime     *workspaceapp.RuntimeService
	workspace   *workspace.Service
	console     *Console
	engine      *asynctask.Engine
	router      http.Handler
	subject     identity.Subject
	actor       workspacedomain.Actor
	session     workspace.ChatSession
	published   ports.AssistantSummary
	catalog     *assistantTestCatalog
	replayer    *assistantTestReplayer
	authRevoked atomic.Bool
}

func newAssistantFixture(t *testing.T, configure ...func(*assistantFixture)) *assistantFixture {
	t.Helper()
	ctx := t.Context()
	pool, cleanup, err := dbtest.OpenIsolatedSchemaPool(ctx, dbtest.PoolOptions{MaxConns: 8})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cleanup(context.Background()); err != nil {
			t.Error(err)
		}
	})
	_, err = pool.Exec(ctx, `INSERT INTO iam_tenants(tenant_id,tenant_name) VALUES('assistant-tenant','Assistant');
 INSERT INTO iam_accounts(user_id,tenant_id,username,password_hash,user_type) VALUES('assistant-user','assistant-tenant','assistant-user','test',4),('assistant-peer','assistant-tenant','assistant-peer','test',4),('assistant-tenant-admin','assistant-tenant','assistant-tenant-admin','test',3);
 INSERT INTO ai_groups(id,tenant_id,name,retail_price_book_id,default_user_multiplier,user_default_visible,status) VALUES('50000000-0000-4000-8000-000000000001','assistant-tenant','Default','50000000-0000-4000-8000-000000000002',1,true,'active');`)
	if err != nil {
		t.Fatal(err)
	}
	f := &assistantFixture{pool: pool, catalog: &assistantTestCatalog{}, replayer: &assistantTestReplayer{}}
	f.actor = workspacedomain.Actor{UserID: "assistant-user", TenantID: "assistant-tenant", Role: workspacedomain.RoleCustomer}
	f.subject = identity.Subject{AuthMethod: identity.AuthMethodJWT, Scope: identity.ScopeUser, TenantID: f.actor.TenantID, UserID: f.actor.UserID, JWTAuthUserID: f.actor.UserID, JWTAuthUserType: 4, JWTSessionID: uuid.NewString(), JWTCredentialVersion: 1, RequestSource: identity.RequestSourceWebChat}
	store := workspacePG.NewAssistantStore(pool)
	f.service = workspaceapp.NewAssistantService(store)
	f.runtime = workspaceapp.NewRuntimeService(store, workspace.RuntimeCatalogAdapter{Catalog: f.catalog})
	repo := legacyPG.NewWorkspaceRepo(pool, nil, nil)
	f.workspace = workspace.NewService(repo, workspace.WithChatCatalog(f.catalog), workspace.WithChatWriter(repo), workspace.WithChatRuntimeWriter(repo), workspace.WithAssistantRuntime(f.runtime))
	draft, err := f.service.Create(ctx, f.actor, assistantTestDefinition("SYSTEM-V1 {{topic}}"), ports.Mutation{IdempotencyKey: "create"})
	if err != nil {
		t.Fatal(err)
	}
	f.published, err = f.service.SaveVersion(ctx, f.actor, draft.AssistantID, ports.PublishAssistant{}, ports.Mutation{IdempotencyKey: "publish", ExpectedRevision: draft.Revision})
	if err != nil {
		t.Fatal(err)
	}
	f.session, err = f.workspace.CreateChatSession(ctx, workspace.Owner{Scope: identity.ScopeUser, TenantID: f.actor.TenantID, UserID: f.actor.UserID}, workspace.CreateChatSessionInput{Actor: f.actor, AssistantID: draft.AssistantID, Values: map[string]string{"topic": "私有输入"}})
	if err != nil {
		t.Fatal(err)
	}
	if f.session.ModelCode != "preferred-model" || f.session.AssistantVersionID != f.published.VersionID || !f.session.AssistantBound {
		t.Fatalf("session binding: %+v", f.session)
	}
	resolver := asynctask.SubjectResolverFunc(func(_ context.Context, ref asynctask.SubjectRef) (identity.Subject, error) {
		if f.authRevoked.Load() {
			return identity.Subject{}, errors.New("revoked")
		}
		s := f.subject
		s.JWTAuthUserID = ref.JWTAuthUserID
		s.JWTAuthUserType = ref.JWTAuthUserType
		s.UserID = ref.UserID
		return s, nil
	})
	f.engine, err = asynctask.New(asynctask.Config{Workers: 2, PollInterval: 20 * time.Millisecond, LeaseTTL: 3 * time.Second, ReapInterval: 50 * time.Millisecond}, asynctask.Deps{Pool: pool, Logger: zap.NewNop(), Subjects: resolver})
	if err != nil {
		t.Fatal(err)
	}
	claims := &auth.Claims{PrincipalType: "user", TokenUse: "access", SessionID: f.subject.JWTSessionID, CredentialVersion: 1, UserType: 4, TenantID: f.actor.TenantID, UserID: f.actor.UserID}
	f.console = New(Deps{Logger: zap.NewNop(), TokenVerifier: workspaceAccessVerifier{claims}, AssistantRuntime: f.runtime, TaskSubjects: resolver, TaskAdmission: &assistantTestAdmission{}, WorkspaceSessions: f.workspace, WorkspaceMessages: f.workspace})
	f.console.gateway = f.replayer
	for _, apply := range configure {
		apply(f)
	}
	f.console.RegisterAssistantTaskHandler(f.engine)
	router := chi.NewRouter()
	f.console.Routes(router)
	f.router = router
	return f
}
func assistantTestDefinition(instructions string) ports.AssistantDefinition {
	return ports.AssistantDefinition{Name: "Private assistant", Instructions: instructions, Inputs: []ports.InputField{{Name: "topic", Label: "Topic", Type: "long_text", Required: true}}, ModelPreference: "preferred-model", OutputMode: "chat"}
}
func (f *assistantFixture) start(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	f.engine.Start(ctx)
	t.Cleanup(func() {
		cancel()
		stop, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		f.engine.Stop(stop)
	})
}
func (f *assistantFixture) request(method, path, key, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer verified")
	r.Header.Set("Content-Type", "application/json")
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	return w
}
func (f *assistantFixture) submit(t *testing.T, key, body string) string {
	t.Helper()
	w := f.request("POST", "/runtime/v1/chat/sessions/"+f.session.ID+"/tasks", key, body)
	if w.Code != 202 {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	var out struct{ ID string }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.ID == "" {
		t.Fatal(w.Body, err)
	}
	return out.ID
}
func (f *assistantFixture) wait(t *testing.T, id string) asynctask.TaskView {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		v, err := f.engine.Get(t.Context(), f.subject, id)
		if err != nil {
			t.Fatal(err)
		}
		if v.Status != domain.TaskPending && v.Status != domain.TaskRunning {
			return v
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("task did not finish")
	return asynctask.TaskView{}
}

func TestAssistantTaskUsesPinnedTemplateTrustedHistoryAndOneChargeIdentity(t *testing.T) {
	f := newAssistantFixture(t)
	f.start(t)
	for _, body := range []string{`{"content":"hello","messages":[{"role":"system","content":"override"}]}`, `{"content":"hello","assistant_version_id":"other"}`, `{"content":"hello","model":"other"}`} {
		if w := f.request("POST", "/runtime/v1/chat/sessions/"+f.session.ID+"/tasks", "bad", body); w.Code != 400 {
			t.Fatal("accepted forged input", w.Code, w.Body)
		}
	}
	if w := f.request("POST", "/runtime/v1/chat/sessions/"+f.session.ID+"/tasks", "", `{"content":"hello"}`); w.Code != 400 {
		t.Fatal("missing idempotency", w.Code)
	}
	id := f.submit(t, "turn-1", `{"content":"hello"}`)
	v := f.wait(t, id)
	if v.Status != domain.TaskCompleted || v.CallerCharge != 23 || f.replayer.count() != 1 {
		t.Fatal("first run", v, f.replayer.count())
	}
	if replay := f.submit(t, "turn-1", `{"content":"hello"}`); replay != id {
		t.Fatal("duplicate task", replay, id)
	}
	if w := f.request("POST", "/runtime/v1/chat/sessions/"+f.session.ID+"/tasks", "turn-1", `{"content":"changed"}`); w.Code != 409 {
		t.Fatal("changed-key replay", w.Code, w.Body)
	}
	call := f.replayer.input(0)
	if call.RequestID != v.RequestID || !call.BillingOriginAt.Equal(v.CreatedAt) || call.ExecutionMode != coreruntime.ExecutionModeAsync || call.Subject.ForcedGroupID != assistantTestGroup {
		t.Fatal("runtime accounting identity changed", call)
	}
	var payload struct{ Messages []consoleChatMessage }
	if err := json.Unmarshal(call.Body, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Messages) != 2 || payload.Messages[0].Role != "system" || payload.Messages[0].Content != "SYSTEM-V1 私有输入" || payload.Messages[1].Content != "hello" {
		t.Fatal("untrusted prompt", string(call.Body))
	}
	for i := 0; i < 3; i++ {
		if w := f.request("GET", "/runtime/v1/chat/sessions/"+f.session.ID+"/tasks/"+id, "", ""); w.Code != 200 || strings.Contains(w.Body.String(), "SYSTEM-V1") {
			t.Fatal("query leak", w.Code, w.Body)
		}
	}
	if w := f.request("GET", "/runtime/v1/chat/sessions/"+f.session.ID+"/tasks/"+id+"/events", "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "event: snapshot") || strings.Contains(w.Body.String(), "SYSTEM-V1") {
		t.Fatal("SSE result", w.Code, w.Body)
	}
	if f.replayer.count() != 1 {
		t.Fatal("read triggered invocation")
	}
	draft, err := f.service.UpdateDraft(t.Context(), f.actor, f.published.ID, assistantTestDefinition("SYSTEM-V2 {{topic}}"), ports.Mutation{IdempotencyKey: "edit", ExpectedRevision: f.published.Revision})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.SaveVersion(t.Context(), f.actor, draft.AssistantID, ports.PublishAssistant{}, ports.Mutation{IdempotencyKey: "v2", ExpectedRevision: draft.Revision}); err != nil {
		t.Fatal(err)
	}
	run, err := f.runtime.Run(t.Context(), f.actor, f.session.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	regenerated := f.submit(t, "regenerate", fmt.Sprintf(`{"regenerate_message_id":%q}`, run.AssistantMessageID))
	if v := f.wait(t, regenerated); v.Status != domain.TaskCompleted || v.RequestID == call.RequestID {
		t.Fatal("regeneration", v)
	}
	_ = json.Unmarshal(f.replayer.input(1).Body, &payload)
	if len(payload.Messages) != 2 || payload.Messages[0].Content != "SYSTEM-V1 私有输入" || payload.Messages[1].Content != "hello" {
		t.Fatal("regeneration context", payload)
	}
	third := f.submit(t, "turn-2", `{"content":"continue"}`)
	if v := f.wait(t, third); v.Status != domain.TaskCompleted {
		t.Fatal(v)
	}
	_ = json.Unmarshal(f.replayer.input(2).Body, &payload)
	if len(payload.Messages) != 4 || payload.Messages[2].Content != "reply-2" || payload.Messages[3].Content != "continue" {
		t.Fatal("history did not choose regenerated reply", payload)
	}
	if w := f.request("POST", "/runtime/v1/chat/sessions/"+f.session.ID+"/messages:stream", "", `{"messages":[{"role":"user","content":"bypass"}]}`); w.Code != 409 {
		t.Fatal("legacy runtime bypass", w.Code, w.Body)
	}
	if f.replayer.count() != 3 {
		t.Fatal("extra runtime call")
	}
}

func TestAssistantPrivateTasksCannotBeReadThroughTenantTaskAPIs(t *testing.T) {
	f := newAssistantFixture(t)
	id := f.submit(t, "private", `{"content":"secret-user-content"}`)
	for _, viewer := range []identity.Subject{{Scope: identity.ScopeTenant, TenantID: f.subject.TenantID}, {Scope: identity.ScopeUser, TenantID: f.subject.TenantID, UserID: "assistant-peer"}, {Scope: identity.ScopeTenant, TenantID: "other"}} {
		if _, err := f.engine.Get(t.Context(), viewer, id); !errors.Is(err, asynctask.ErrNotFound) {
			t.Fatal("private task read", viewer, err)
		}
		if _, err := f.engine.Cancel(t.Context(), viewer, id); !errors.Is(err, asynctask.ErrNotFound) {
			t.Fatal("private task cancelled", viewer, err)
		}
		page, err := f.engine.List(t.Context(), viewer, asynctask.ListFilter{Types: []string{assistantChatTaskType}})
		if err != nil || len(page.Data) != 0 {
			t.Fatal("private task listed", page, err)
		}
		if _, err := f.engine.List(t.Context(), viewer, asynctask.ListFilter{Types: []string{assistantChatTaskType}, StartingAfter: id}); err == nil {
			t.Fatal("private task used as cursor")
		}
	}
	if w := f.request("GET", "/runtime/v1/chat/sessions/"+uuid.NewString()+"/tasks/"+id, "", ""); w.Code != 404 {
		t.Fatal("cross-session task read", w.Code)
	}
}

func TestAssistantQueuedWorkRechecksCurrentAuthority(t *testing.T) {
	for _, change := range []string{"assistant", "model", "session", "identity"} {
		t.Run(change, func(t *testing.T) {
			f := newAssistantFixture(t)
			id := f.submit(t, "queued", `{"content":"hello"}`)
			switch change {
			case "assistant":
				if _, err := f.service.SetState(t.Context(), f.actor, f.published.ID, workspacedomain.StateDisabled, ports.Mutation{IdempotencyKey: "disable", ExpectedRevision: f.published.Revision}); err != nil {
					t.Fatal(err)
				}
			case "model":
				f.catalog.blocked.Store(true)
			case "session":
				if err := f.workspace.DeleteChatSession(t.Context(), workspace.Owner{Scope: identity.ScopeUser, TenantID: f.actor.TenantID, UserID: f.actor.UserID}, f.session.ID); err != nil {
					t.Fatal(err)
				}
			case "identity":
				f.authRevoked.Store(true)
			}
			f.start(t)
			v := f.wait(t, id)
			if v.Status != domain.TaskFailed || f.replayer.count() != 0 || v.CallerCharge != 0 {
				t.Fatal("queued unauthorized execution", v, f.replayer.count())
			}
		})
	}
}

func TestAssistantViewerDisconnectDoesNotCancelAndExplicitCancelKeepsCharge(t *testing.T) {
	f := newAssistantFixture(t)
	f.replayer.block = make(chan struct{})
	f.replayer.entered = make(chan struct{}, 1)
	f.replayer.progress = true
	f.start(t)
	id := f.submit(t, "long", `{"content":"hello"}`)
	select {
	case <-f.replayer.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("runtime never started")
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := httptest.NewRequest("GET", "/runtime/v1/chat/sessions/"+f.session.ID+"/tasks/"+id+"/events", nil).WithContext(ctx)
	r.Header.Set("Authorization", "Bearer verified")
	w := &disconnectingAssistantViewer{ResponseRecorder: httptest.NewRecorder(), cancel: cancel}
	f.router.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), "reply-1") {
		t.Fatal("partial output not persisted", w.Body)
	}
	v, err := f.engine.Get(t.Context(), f.subject, id)
	if err != nil || v.Status != domain.TaskRunning || f.replayer.count() != 1 {
		t.Fatal("viewer disconnected execution", v, err)
	}
	if _, err := f.engine.Cancel(t.Context(), f.subject, id); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		run, err := f.runtime.Run(t.Context(), f.actor, f.session.ID, id)
		if err == nil && run.Status == "cancelled" {
			if run.CallerChargeMicro != 17 || run.Content != "reply-1" {
				t.Fatal("cancel lost outcome", run)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("cancelled run did not settle")
}

type disconnectingAssistantViewer struct {
	*httptest.ResponseRecorder
	cancel context.CancelFunc
}

func (w *disconnectingAssistantViewer) Flush() { w.ResponseRecorder.Flush(); w.cancel() }

func TestAssistantProtocolRejectsUnknownFieldsBeforePersistence(t *testing.T) {
	var input assistantTaskSubmission
	for _, raw := range []string{`{"session_id":"x","content":"hi","owner_id":"other"}`, `{"content":"hi"} {}`, `[]`} {
		if strictAssistantJSON([]byte(raw), &input) == nil {
			t.Fatal("accepted", raw)
		}
	}
	var inputTask assistantTaskInput
	if err := strictAssistantJSON([]byte(`{"session_id":"x","content":"hi","assistant_id":"a","assistant_version_id":"v"}`), &inputTask); err != nil {
		t.Fatal(err)
	}
	if inputTask.SessionID != "x" || inputTask.Content != "hi" || inputTask.VersionID != "v" {
		t.Fatal(inputTask)
	}
}

func TestAssistantOfficialContinuationFollowsConsentAndVersionRevocation(t *testing.T) {
	f := newAssistantFixture(t)
	ctx := t.Context()
	admin := workspacedomain.Actor{UserID: "official-admin", Role: workspacedomain.RolePlatformAdmin}
	tenant := workspacedomain.Actor{UserID: "assistant-tenant-admin", TenantID: f.actor.TenantID, Role: workspacedomain.RoleTenant}
	if _, err := f.pool.Exec(ctx, `INSERT INTO iam_accounts(user_id,username,password_hash,user_type) VALUES('official-admin','official-admin','test',2)`); err != nil {
		t.Fatal(err)
	}
	d, err := f.service.Create(ctx, admin, assistantTestDefinition("OFFICIAL-V1 {{topic}}"), ports.Mutation{IdempotencyKey: "official"})
	if err != nil {
		t.Fatal(err)
	}
	v1, err := f.service.SaveVersion(ctx, admin, d.AssistantID, ports.PublishAssistant{}, ports.Mutation{IdempotencyKey: "publish-official", ExpectedRevision: d.Revision})
	if err != nil {
		t.Fatal(err)
	}
	createSession := func() (workspace.ChatSession, error) {
		return f.workspace.CreateChatSession(ctx, workspace.Owner{Scope: identity.ScopeUser, TenantID: f.actor.TenantID, UserID: f.actor.UserID}, workspace.CreateChatSessionInput{Actor: f.actor, AssistantID: d.AssistantID, Values: map[string]string{"topic": "test"}})
	}
	if _, err := createSession(); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("official implicitly enabled", err)
	}
	on, err := f.service.SetOfficialSettings(ctx, tenant, d.AssistantID, ports.OfficialSettingsInput{Enabled: true, AcceptedVersionID: v1.VersionID}, ports.Mutation{IdempotencyKey: "enable"})
	if err != nil {
		t.Fatal(err)
	}
	old, err := createSession()
	if err != nil {
		t.Fatal(err)
	}
	d2, err := f.service.UpdateDraft(ctx, admin, d.AssistantID, assistantTestDefinition("OFFICIAL-V2 {{topic}}"), ports.Mutation{IdempotencyKey: "edit-official", ExpectedRevision: v1.Revision})
	if err != nil {
		t.Fatal(err)
	}
	v2, err := f.service.SaveVersion(ctx, admin, d.AssistantID, ports.PublishAssistant{}, ports.Mutation{IdempotencyKey: "publish-official-2", ExpectedRevision: d2.Revision})
	if err != nil {
		t.Fatal(err)
	}
	stillOld, err := createSession()
	if err != nil || stillOld.AssistantVersionID != v1.VersionID {
		t.Fatal("implicit upgrade", stillOld, err)
	}
	on, err = f.service.SetOfficialSettings(ctx, tenant, d.AssistantID, ports.OfficialSettingsInput{Enabled: true, AcceptedVersionID: v2.VersionID}, ports.Mutation{IdempotencyKey: "upgrade", ExpectedRevision: on.Revision})
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := createSession()
	if err != nil || fresh.AssistantVersionID != v2.VersionID {
		t.Fatal("missing upgrade", fresh, err)
	}
	resolved, err := f.runtime.ResolveSession(ctx, f.actor, old.ID)
	if err != nil || resolved.Template.VersionID != v1.VersionID || resolved.Template.Instructions != "OFFICIAL-V1 test" {
		t.Fatal("old session changed", resolved, err)
	}
	off, err := f.service.SetOfficialSettings(ctx, tenant, d.AssistantID, ports.OfficialSettingsInput{Enabled: false}, ports.Mutation{IdempotencyKey: "off", ExpectedRevision: on.Revision})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.runtime.ResolveSession(ctx, f.actor, old.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("disabled continued", err)
	}
	if _, err := f.service.SetOfficialSettings(ctx, tenant, d.AssistantID, ports.OfficialSettingsInput{Enabled: true, AcceptedVersionID: v2.VersionID}, ports.Mutation{IdempotencyKey: "on", ExpectedRevision: off.Revision}); err != nil {
		t.Fatal(err)
	}
	revoked, err := f.service.RevokeVersion(ctx, admin, d.AssistantID, v1.VersionID, ports.Mutation{IdempotencyKey: "revoke", ExpectedRevision: v2.Revision})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.runtime.ResolveSession(ctx, f.actor, old.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("revoked continued", err)
	}
	if _, err := f.runtime.ResolveSession(ctx, f.actor, fresh.ID); err != nil {
		t.Fatal("revoked unrelated version", err)
	}
	if _, err := f.service.SetDistribution(ctx, admin, d.AssistantID, ports.DistributionInput{Audience: workspacedomain.AudienceSelectedTenants}, ports.Mutation{IdempotencyKey: "restrict", ExpectedRevision: revoked.Revision}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runtime.ResolveSession(ctx, f.actor, fresh.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("grant removal bypassed", err)
	}
}

func TestAssistantConcurrentTurnsRejectInterleavingAndDoNotReuseFailedHistory(t *testing.T) {
	f := newAssistantFixture(t)
	f.replayer.block = make(chan struct{})
	f.replayer.entered = make(chan struct{}, 1)
	f.start(t)
	first := f.submit(t, "first", `{"content":"first"}`)
	select {
	case <-f.replayer.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first did not start")
	}
	second := f.submit(t, "concurrent", `{"content":"must not enter history"}`)
	if v := f.wait(t, second); v.Status != domain.TaskFailed || v.CallerCharge != 0 || v.ErrorCode != "assistant_conflict" {
		t.Fatal(v)
	}
	if f.replayer.count() != 1 {
		t.Fatal("concurrent upstream calls")
	}
	close(f.replayer.block)
	if v := f.wait(t, first); v.Status != domain.TaskCompleted {
		t.Fatal(v)
	}
	third := f.submit(t, "third", `{"content":"after"}`)
	if v := f.wait(t, third); v.Status != domain.TaskCompleted {
		t.Fatal(v)
	}
	if strings.Contains(string(f.replayer.input(1).Body), "must not enter history") {
		t.Fatal("failed turn contaminated history")
	}
}

func TestAssistantFinalGuardPreventsInvocationAndDeletedTemplatesStayBound(t *testing.T) {
	f := newAssistantFixture(t)
	f.replayer.beforeCheck = func() { f.catalog.blocked.Store(true) }
	f.start(t)
	id := f.submit(t, "before-attempt", `{"content":"hello"}`)
	if v := f.wait(t, id); v.Status != domain.TaskFailed || v.CallerCharge != 0 || f.replayer.count() != 0 {
		t.Fatal(v)
	}
	if _, err := f.pool.Exec(t.Context(), `DELETE FROM ai_assistants WHERE id=$1`, f.published.ID); err != nil {
		t.Fatal(err)
	}
	owner := workspace.Owner{Scope: identity.ScopeUser, TenantID: f.actor.TenantID, UserID: f.actor.UserID}
	session, err := f.workspace.GetChatSession(t.Context(), owner, f.session.ID)
	if err != nil || !session.AssistantBound || session.AssistantID != "" {
		t.Fatal("missing tombstone", session, err)
	}
	if w := f.request("POST", "/runtime/v1/chat/sessions/"+f.session.ID+"/messages:stream", "", `{"messages":[{"role":"user","content":"bypass"}]}`); w.Code != 409 {
		t.Fatal("deleted template bypass", w.Code, w.Body)
	}
	if _, err := f.runtime.Run(t.Context(), f.actor, f.session.ID, id); err != nil {
		t.Fatal("lost private history", err)
	}
}

func TestAssistantSessionCreationValidatesFieldsAndUsesAvailableFallback(t *testing.T) {
	f := newAssistantFixture(t)
	owner := workspace.Owner{Scope: identity.ScopeUser, TenantID: f.actor.TenantID, UserID: f.actor.UserID}
	for _, input := range []workspace.CreateChatSessionInput{
		{Actor: f.actor, AssistantID: f.published.ID},
		{Actor: f.actor, AssistantID: f.published.ID, Values: map[string]string{"topic": "ok", "extra": "inject"}},
		{Actor: f.actor, AssistantID: f.published.ID, Values: map[string]string{"topic": "ok"}, GroupID: uuid.NewString()},
		{Actor: f.actor, AssistantID: f.published.ID, Values: map[string]string{"topic": "ok"}, ModelCode: "unavailable"},
		{Actor: f.actor, ModelCode: "default-model", GroupID: assistantTestGroup, AssistantVersionID: f.published.VersionID},
	} {
		if _, err := f.workspace.CreateChatSession(t.Context(), owner, input); err == nil {
			t.Fatal("accepted invalid session", input)
		}
	}
	definition := assistantTestDefinition("fallback {{topic}}")
	definition.ModelPreference = "not-in-current-catalog"
	d, err := f.service.Create(t.Context(), f.actor, definition, ports.Mutation{IdempotencyKey: "fallback"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.SaveVersion(t.Context(), f.actor, d.AssistantID, ports.PublishAssistant{}, ports.Mutation{IdempotencyKey: "fallback-publish", ExpectedRevision: d.Revision}); err != nil {
		t.Fatal(err)
	}
	session, err := f.workspace.CreateChatSession(t.Context(), owner, workspace.CreateChatSessionInput{Actor: f.actor, AssistantID: d.AssistantID, Values: map[string]string{"topic": "ok"}})
	if err != nil || session.ModelCode != "default-model" || session.GroupID != assistantTestGroup {
		t.Fatal("fallback", session, err)
	}
}

func TestAssistantAbandonedRunNeverAutomaticallyRepeatsUpstream(t *testing.T) {
	f := newAssistantFixture(t)
	ctx := t.Context()
	id := f.submit(t, "abandoned", `{"content":"abandoned input"}`)
	requestID := "atsk_" + id + "_1"
	if _, err := f.pool.Exec(ctx, `UPDATE ai_async_tasks SET status='running',request_id=$2,attempt_count=1,worker_id='dead-worker',lease_expires_at=now()+interval '1 minute' WHERE id=$1`, id, requestID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runtime.BeginTurn(ctx, f.actor, f.session.ID, id, requestID, ports.AssistantTurnInput{Content: "abandoned input"}); err != nil {
		t.Fatal(err)
	}
	if err := f.runtime.Progress(ctx, f.actor, f.session.ID, id, requestID, "partial before crash"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE ai_async_tasks SET lease_expires_at=now()-interval '1 second' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	f.start(t)
	if v := f.wait(t, id); v.Status != domain.TaskFailed || f.replayer.count() != 0 {
		t.Fatal("crashed task replayed", v)
	}
	next := f.submit(t, "after-crash", `{"content":"new explicit request"}`)
	if v := f.wait(t, next); v.Status != domain.TaskCompleted {
		t.Fatal(v)
	}
	run, err := f.runtime.Run(ctx, f.actor, f.session.ID, id)
	if err != nil || run.Status != "interrupted" || run.Content != "partial before crash" {
		t.Fatal("abandoned run", run, err)
	}
	if f.replayer.count() != 1 || strings.Contains(string(f.replayer.input(0).Body), "abandoned input") {
		t.Fatal("crashed turn reused")
	}
	if same := f.submit(t, "abandoned", `{"content":"abandoned input"}`); same != id {
		t.Fatal("crash retry changed identity")
	}
}

func TestAssistantTenantTrialRunsAsTenantAndKeepsSessionPrivate(t *testing.T) {
	f := newAssistantFixture(t)
	f.actor = workspacedomain.Actor{UserID: "assistant-tenant-admin", TenantID: f.actor.TenantID, Role: workspacedomain.RoleTenant}
	f.subject.Scope, f.subject.UserID, f.subject.JWTAuthUserID, f.subject.JWTAuthUserType = identity.ScopeTenant, "", f.actor.UserID, 3
	f.console.tokenVerifier = workspaceAccessVerifier{&auth.Claims{PrincipalType: "user", TokenUse: "access", SessionID: f.subject.JWTSessionID, CredentialVersion: 1, UserType: 3, TenantID: f.actor.TenantID, UserID: f.actor.UserID}}
	d, err := f.service.Create(t.Context(), f.actor, assistantTestDefinition("TENANT {{topic}}"), ports.Mutation{IdempotencyKey: "tenant-create"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.SaveVersion(t.Context(), f.actor, d.AssistantID, ports.PublishAssistant{}, ports.Mutation{IdempotencyKey: "tenant-publish", ExpectedRevision: d.Revision}); err != nil {
		t.Fatal(err)
	}
	f.session, err = f.workspace.CreateChatSession(t.Context(), workspace.Owner{Scope: identity.ScopeTenant, TenantID: f.actor.TenantID}, workspace.CreateChatSessionInput{Actor: f.actor, AssistantID: d.AssistantID, Values: map[string]string{"topic": "trial"}})
	if err != nil {
		t.Fatal(err)
	}
	f.start(t)
	id := f.submit(t, "tenant-trial", `{"content":"test"}`)
	if v := f.wait(t, id); v.Status != domain.TaskCompleted || v.CallerCharge != 23 {
		t.Fatal(v)
	}
	call := f.replayer.input(0)
	if call.Subject.Scope != identity.ScopeTenant || call.Subject.UserID != "" || call.Subject.JWTAuthUserID != f.actor.UserID {
		t.Fatal("incorrect billed subject", call.Subject)
	}
	if _, err := f.engine.Get(t.Context(), identity.Subject{Scope: identity.ScopeUser, TenantID: f.actor.TenantID, UserID: "assistant-user"}, id); !errors.Is(err, asynctask.ErrNotFound) {
		t.Fatal("tenant trial exposed", err)
	}
}
