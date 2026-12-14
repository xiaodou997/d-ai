package console

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"net/http"
	"os"
	"sync/atomic"
	"testing"
	"xiaodou/dai/internal/ai/asynctask"
	"xiaodou/dai/internal/ai/core/identity"
	coreruntime "xiaodou/dai/internal/ai/core/runtime"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/gateway"
	pg "xiaodou/dai/internal/ai/workspace/adapters/postgres"
	app "xiaodou/dai/internal/ai/workspace/application"
	"xiaodou/dai/internal/ai/workspace/ports"
)

type presentationReplay struct {
	calls  atomic.Int32
	output string
	before func()
}

func (*presentationReplay) ExecuteRuntime(http.ResponseWriter, *http.Request, domain.CapabilityType, gateway.RuntimeOverride, *identity.Subject, bool) coreruntime.Result {
	panic("unexpected synchronous runtime")
}
func (r *presentationReplay) Replay(ctx context.Context, in gateway.ReplayInput) gateway.ReplayResult {
	if r.before != nil {
		r.before()
	}
	if in.BeforeAttempt(ctx) != nil {
		return gateway.ReplayResult{StatusCode: 403}
	}
	r.calls.Add(1)
	if in.RequestID == "" || in.BillingOriginAt.IsZero() || in.Subject.ForcedGroupID != assistantTestGroup {
		panic("missing billing/admission context")
	}
	data, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]string{"content": r.output}}}})
	return gateway.ReplayResult{StatusCode: 200, Body: []byte("data: " + string(data) + "\n\ndata: [DONE]\n\n"), Request: &coreruntime.Result{RequestStatus: "success", CallerChargeMicro: 23, RequestID: in.RequestID}}
}
func presentationFixture(t *testing.T, out string) (*assistantFixture, *presentationReplay) {
	r := &presentationReplay{output: out}
	f := newAssistantFixture(t, func(f *assistantFixture) {
		f.console.presentationLibrary = app.NewPresentationService(pg.NewPresentationStore(f.pool))
		f.console.workspaceModels = f.catalog
		f.console.gateway = r
		f.console.RegisterPresentationTaskHandler(f.engine)
	})
	return f, r
}
func presentationSubmit(t *testing.T, f *assistantFixture, key, body string) string {
	t.Helper()
	w := f.request("POST", "/runtime/v1/presentations/tasks", key, body)
	if w.Code != 202 {
		t.Fatalf("submit %d %s", w.Code, w.Body)
	}
	var v struct{ ID string }
	if json.Unmarshal(w.Body.Bytes(), &v) != nil || v.ID == "" {
		t.Fatal(w.Body)
	}
	return v.ID
}
func TestPresentationTasksDurableIdempotentPrivateAndCharged(t *testing.T) {
	raw, e := os.ReadFile("../../../apps/portal/src/features/ai/presentations/demo-plan.json")
	if e != nil {
		t.Fatal(e)
	}
	f, r := presentationFixture(t, string(raw))
	body := fmt.Sprintf(`{"kind":"plan","brief":"主题材料","style_id":"blueprint","group_id":%q,"model_code":"preferred-model"}`, assistantTestGroup)
	id := presentationSubmit(t, f, "one-plan", body)
	if again := presentationSubmit(t, f, "one-plan", body); again != id {
		t.Fatal("duplicate task")
	}
	// Execution starts after submission, exercising the persisted input path.
	f.start(t)
	v := f.wait(t, id)
	if v.Status != domain.TaskCompleted || v.CallerCharge != 23 || r.calls.Load() != 1 {
		t.Fatal(v.Status, v.ErrorCode, r.calls.Load())
	}
	var result presentationTaskResult
	if json.Unmarshal(v.Output, &result) != nil || result.State != "design_ready" || len(result.Plan.Pages) != 10 {
		t.Fatal(string(v.Output))
	}
	for _, subject := range []identity.Subject{{AuthMethod: identity.AuthMethodJWT, Scope: identity.ScopeUser, TenantID: f.subject.TenantID, UserID: "assistant-peer", JWTAuthUserID: "assistant-peer", JWTAuthUserType: 4, JWTSessionID: uuid.NewString()}, {AuthMethod: identity.AuthMethodJWT, Scope: identity.ScopeTenant, TenantID: f.subject.TenantID, JWTAuthUserID: "assistant-tenant-admin", JWTAuthUserType: 3, JWTSessionID: uuid.NewString()}} {
		if _, e = f.engine.Get(t.Context(), subject, id); e == nil {
			t.Fatal("private generation exposed")
		}
	}
	if w := f.request("GET", "/runtime/v1/presentations/tasks/"+id, "", ""); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
}
func TestPresentationInvalidDesignRetainsUsageWithoutRetry(t *testing.T) {
	f, r := presentationFixture(t, `{"pages":[],"title":"bad"}`)
	f.start(t)
	id := presentationSubmit(t, f, "invalid-plan", fmt.Sprintf(`{"kind":"plan","brief":"材料","style_id":"business","group_id":%q,"model_code":"preferred-model"}`, assistantTestGroup))
	v := f.wait(t, id)
	if v.Status != domain.TaskFailed || v.ErrorCode != "invalid_design" || v.CallerCharge != 23 || r.calls.Load() != 1 {
		t.Fatal(v.Status, v.ErrorCode, v.CallerCharge, r.calls.Load())
	}
}
func TestPresentationRechecksModelAndRejectsStaleRewrite(t *testing.T) {
	f, r := presentationFixture(t, `{"text":"改写后的内容"}`)
	f.start(t)
	raw, e := os.ReadFile("../../../apps/portal/public/presentation-samples/blueprint.json")
	if e != nil {
		t.Fatal(e)
	}
	saved, e := f.console.presentationLibrary.SavePresentation(t.Context(), f.actor, "", ports.PresentationWrite{Document: string(raw)}, ports.Mutation{IdempotencyKey: "doc"})
	if e != nil {
		t.Fatal(e)
	}
	var doc struct {
		Slides []struct {
			ID       string `json:"id"`
			Elements []struct {
				ID   string `json:"id"`
				Type string `json:"type"`
			} `json:"elements"`
		} `json:"slides"`
	}
	_ = json.Unmarshal(raw, &doc)
	element := ""
	for _, el := range doc.Slides[0].Elements {
		if el.Type == "text" {
			element = el.ID
			break
		}
	}
	input := presentationTaskSubmission{Kind: "rewrite", GroupID: assistantTestGroup, ModelCode: "preferred-model", StyleID: "blueprint", Brief: "更简洁", DocumentID: saved.ID, BaseRevision: 2, SlideID: doc.Slides[0].ID, ElementID: element}
	body, _ := json.Marshal(input)
	if w := f.request("POST", "/runtime/v1/presentations/tasks", "stale", string(body)); w.Code != 409 {
		t.Fatal(w.Code, w.Body)
	}
	if r.calls.Load() != 0 {
		t.Fatal("stale revision charged")
	}
	input.BaseRevision = 1
	body, _ = json.Marshal(input)
	r.before = func() { f.catalog.blocked.Store(true) }
	id := presentationSubmit(t, f, "revoked-model", string(body))
	v := f.wait(t, id)
	if v.Status != domain.TaskFailed || v.CallerCharge != 0 || r.calls.Load() != 0 {
		t.Fatal("revoked model executed")
	}
}

var _ asynctask.Handler = (*presentationTaskHandler)(nil)
