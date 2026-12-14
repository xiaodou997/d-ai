package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
	"xiaodou/dai/internal/auth"
	"xiaodou/dai/libs/go/server"
)

type assistantContractStub struct {
	actor    domain.Actor
	id       string
	mutation ports.Mutation
	calls    int
}

func (s *assistantContractStub) Create(_ context.Context, a domain.Actor, d ports.AssistantDefinition, m ports.Mutation) (ports.AssistantDraft, error) {
	s.actor = a
	s.mutation = m
	s.calls++
	return ports.AssistantDraft{AssistantID: "48000000-0000-4000-8000-000000000001", Revision: 1, DraftRevision: 1, Definition: d}, nil
}
func (s *assistantContractStub) UpdateDraft(_ context.Context, a domain.Actor, id string, d ports.AssistantDefinition, m ports.Mutation) (ports.AssistantDraft, error) {
	s.actor = a
	s.id = id
	s.mutation = m
	s.calls++
	return ports.AssistantDraft{AssistantID: id, Definition: d, Revision: 2}, nil
}
func (s *assistantContractStub) SaveVersion(_ context.Context, a domain.Actor, id string, _ ports.PublishAssistant, m ports.Mutation) (ports.AssistantSummary, error) {
	s.actor = a
	s.id = id
	s.mutation = m
	s.calls++
	return ports.AssistantSummary{ID: id, Revision: 3}, nil
}
func (s *assistantContractStub) Copy(context.Context, domain.Actor, string, ports.Mutation) (ports.AssistantDraft, error) {
	return ports.AssistantDraft{}, nil
}
func (s *assistantContractStub) SetState(context.Context, domain.Actor, string, domain.State, ports.Mutation) (ports.AssistantSummary, error) {
	return ports.AssistantSummary{}, nil
}
func (s *assistantContractStub) Preview(context.Context, domain.Actor, string, map[string]string) (ports.AssistantPreview, error) {
	return ports.AssistantPreview{}, nil
}
func (s *assistantContractStub) List(context.Context, domain.Actor, ports.AssistantListQuery) (ports.Page[ports.AssistantSummary], error) {
	return ports.Page[ports.AssistantSummary]{Items: []ports.AssistantSummary{}}, nil
}
func (s *assistantContractStub) Get(context.Context, domain.Actor, string) (ports.AssistantSummary, error) {
	return ports.AssistantSummary{}, nil
}
func (s *assistantContractStub) GetDraft(context.Context, domain.Actor, string) (ports.AssistantDraft, error) {
	return ports.AssistantDraft{}, nil
}
func (s *assistantContractStub) Versions(context.Context, domain.Actor, string, ports.PageRequest) (ports.Page[ports.AssistantVersionView], error) {
	return ports.Page[ports.AssistantVersionView]{Items: []ports.AssistantVersionView{}}, nil
}

func TestAssistantHTTPBindsHeadersPathAndVerifiedActor(t *testing.T) {
	stub := &assistantContractStub{}
	claims := &auth.Claims{PrincipalType: "user", TokenUse: "access", SessionID: "session", UserID: "caller", TenantID: "tenant-a", UserType: 4}
	authDeps := HTTPAuthDeps{TokenVerifier: workspaceIdentityVerifier{claims}}
	router, api := server.New(server.Options{Title: "test", Version: "test"})
	RegisterWorkspace(api, WorkspaceHTTPDeps{UserAuth: authDeps, TenantAuth: authDeps, AdminAuth: authDeps, AssistantCommands: stub, AssistantQueries: stub})
	definition := ports.AssistantDefinition{Name: "test", Instructions: "test", Inputs: []ports.InputField{}, OutputMode: "chat"}
	body, _ := json.Marshal(definition)
	const base = "/api/v1/users/me/workspace/assistants"
	const id = "48000000-0000-4000-8000-000000000001"
	request := func(method, path, key, revision string, payload []byte) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewReader(payload))
		r.Header.Set("Authorization", "Bearer verified")
		r.Header.Set("Content-Type", "application/json")
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		if revision != "" {
			r.Header.Set("X-Expected-Revision", revision)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	if w := request("POST", base, "create-key", "", body); w.Code != 201 {
		t.Fatalf("create %d: %s", w.Code, w.Body)
	}
	if stub.actor.UserID != "caller" || stub.actor.TenantID != "tenant-a" || stub.mutation.IdempotencyKey != "create-key" {
		t.Fatalf("missing identity/header: %+v", stub)
	}
	if w := request("PATCH", base+"/"+id+"/draft", "edit-key", "7", body); w.Code != 200 {
		t.Fatalf("edit %d: %s", w.Code, w.Body)
	}
	if stub.id != id || stub.mutation.ExpectedRevision != 7 || stub.mutation.IdempotencyKey != "edit-key" {
		t.Fatalf("missing path/revision: %+v", stub)
	}
	if w := request("POST", base+"/"+id+"/save", "save-key", "8", []byte(`{"allow_copy":false,"change_note":"v1"}`)); w.Code != 200 {
		t.Fatalf("save %d: %s", w.Code, w.Body)
	}
	calls := stub.calls
	for _, tc := range []struct {
		method, path, key, revision string
		payload                     []byte
	}{
		{"POST", base, "", "", body},
		{"PATCH", base + "/" + id + "/draft", "key", "", body},
		{"PATCH", base + "/" + id + "/draft", "key", "0", body},
		{"POST", base, "key", "", []byte(`{"name":"test","tenant_id":"other"}`)},
	} {
		if w := request(tc.method, tc.path, tc.key, tc.revision, tc.payload); w.Code != 422 {
			t.Fatalf("bad input %d: %s", w.Code, w.Body)
		}
	}
	if stub.calls != calls {
		t.Fatal("invalid request reached command port")
	}
}

func TestAssistantManagementRequiresRecentAuthAndCorrectRole(t *testing.T) {
	mini := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	defer client.Close()
	recent := auth.NewRecentAuthService(client)
	for _, role := range []int{2, 3} {
		claims := &auth.Claims{PrincipalType: "user", TokenUse: "access", SessionID: "session", UserID: "manager", UserType: role}
		prefix := "/api/v1/admin/workspace"
		if role == 3 {
			claims.TenantID = "tenant-a"
			prefix = "/api/v1/tenants/me/workspace"
		}
		deps := HTTPAuthDeps{TokenVerifier: workspaceIdentityVerifier{claims}, RecentAuth: recent}
		stub := &assistantContractStub{}
		router, api := server.New(server.Options{Title: "test", Version: "test"})
		RegisterWorkspace(api, WorkspaceHTTPDeps{AdminAuth: deps, TenantAuth: deps, UserAuth: deps, AssistantCommands: stub, AssistantQueries: stub})
		r := httptest.NewRequest("POST", prefix+"/assistants", bytes.NewReader([]byte(`{}`)))
		r.Header.Set("Authorization", "Bearer verified")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != 401 || stub.calls != 0 {
			t.Fatalf("mutation without recent auth %d", w.Code)
		}
		if err := recent.Mark(t.Context(), "manager", "session", "test"); err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(ports.AssistantDefinition{Name: "test", Instructions: "test", Inputs: []ports.InputField{}, OutputMode: "chat"})
		r = httptest.NewRequest("POST", prefix+"/assistants", bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer verified")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", "key")
		w = httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != 201 || stub.calls != 1 {
			t.Fatalf("authenticated mutation %d: %s", w.Code, w.Body)
		}
		wrong := httptest.NewRequest("GET", "/api/v1/users/me/workspace/assistants", nil)
		wrong.Header.Set("Authorization", "Bearer verified")
		w = httptest.NewRecorder()
		router.ServeHTTP(w, wrong)
		if w.Code != http.StatusForbidden {
			t.Fatalf("manager admitted to customer route: %d", w.Code)
		}
		// Each role needs its own fresh-auth test, even though the fixture uses
		// the same account ID and session string.
		mini.FlushAll()
	}
}
