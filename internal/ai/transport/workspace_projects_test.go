package transport

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
	"xiaodou/dai/internal/auth"
	"xiaodou/dai/libs/go/server"
)

type projectsHTTPStub struct {
	ports.ProjectLibrary
	actor             domain.Actor
	mutation          ports.Mutation
	id, file, variant string
	calls             int
}

func (s *projectsHTTPStub) CreateProject(_ context.Context, a domain.Actor, in ports.CreateProject, m ports.Mutation) (ports.ProjectSummary, error) {
	s.actor = a
	s.mutation = m
	s.calls++
	return ports.ProjectSummary{ID: "53000000-0000-4000-8000-000000000001", Title: in.Title, Revision: 1}, nil
}
func (s *projectsHTTPStub) RenameProject(_ context.Context, a domain.Actor, id string, in ports.CreateProject, m ports.Mutation) (ports.ProjectSummary, error) {
	s.id = id
	return s.CreateProject(context.Background(), a, in, m)
}
func (s *projectsHTTPStub) Restore(_ context.Context, a domain.Actor, kind, id string, m ports.Mutation) error {
	s.actor = a
	s.id = id
	s.variant = kind
	s.mutation = m
	s.calls++
	return nil
}
func (s *projectsHTTPStub) ReadShared(_ context.Context, a domain.Actor, id, file, variant string) (ports.FileContent, error) {
	s.actor = a
	s.id = id
	s.file = file
	s.variant = variant
	s.calls++
	return ports.FileContent{Name: "成果.png", ContentType: "image/png", Data: []byte("authorized bytes")}, nil
}
func TestWorkspaceProjectsHTTPRoleHeadersAndPrivateDownload(t *testing.T) {
	const id = "53000000-0000-4000-8000-000000000001"
	const file = "53000000-0000-4000-8000-000000000002"
	const prefix = "/api/v1/users/me/workspace"
	for _, role := range []int{1, 2, 3, 4} {
		stub := &projectsHTTPStub{}
		claims := &auth.Claims{PrincipalType: "user", TokenUse: "access", SessionID: "session", UserID: "caller", TenantID: "tenant", UserType: role}
		router, api := server.New(server.Options{Title: "test", Version: "test"})
		RegisterWorkspace(api, WorkspaceHTTPDeps{UserAuth: HTTPAuthDeps{TokenVerifier: workspaceIdentityVerifier{claims}}, ProjectLibrary: stub})
		request := func(method, path, body, key, rev string, auth bool) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, prefix+path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			if auth {
				r.Header.Set("Authorization", "Bearer verified")
			}
			if key != "" {
				r.Header.Set("Idempotency-Key", key)
			}
			if rev != "" {
				r.Header.Set("X-Expected-Revision", rev)
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			return w
		}
		w := request("POST", "/projects", `{"title":"test"}`, "create", "", true)
		if role != 4 {
			if w.Code != 403 || stub.calls != 0 {
				t.Fatal(role, w.Code, stub)
			}
			continue
		}
		if w.Code != 200 || stub.actor.UserID != "caller" || stub.actor.TenantID != "tenant" || stub.actor.Role != domain.RoleCustomer || stub.mutation.IdempotencyKey != "create" {
			t.Fatal(w.Code, w.Body, stub)
		}
		w = request("PATCH", "/projects/"+id, `{"title":"rename"}`, "rename", "7", true)
		if w.Code != 200 || stub.id != id || stub.mutation.ExpectedRevision != 7 {
			t.Fatal(w.Code, w.Body, stub)
		}
		calls := stub.calls
		for _, tc := range []struct{ method, path, body, key, rev string }{{"POST", "/projects", `{"title":"test"}`, "", ""}, {"PATCH", "/projects/" + id, `{"title":"test"}`, "x", ""}, {"POST", "/projects", `{"title":"test","tenant_id":"foreign"}`, "x", ""}, {"PATCH", "/projects/not-a-uuid", `{"title":"test"}`, "x", "1"}} {
			w = request(tc.method, tc.path, tc.body, tc.key, tc.rev, true)
			if w.Code < 400 || stub.calls != calls {
				t.Fatal("invalid input reached service", w.Code, w.Body)
			}
		}
		w = request("POST", "/trash/project/"+id+"/restore", "", "restore", "8", true)
		if w.Code != 200 || stub.mutation.ExpectedRevision != 8 || stub.variant != "project" {
			t.Fatal(w.Code, w.Body, stub)
		}
		w = request("GET", "/shared-artifacts/"+id+"/files/"+file+"/content?variant=preview&download=true", "", "", "", true)
		if w.Code != 200 || w.Body.String() != "authorized bytes" || stub.id != id || stub.file != file || stub.variant != "preview" || w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
			t.Fatal(w.Code, w.Header(), w.Body, stub)
		}
		w = request("GET", "/shared-artifacts/"+id+"/files/"+file+"/content", "", "", "", false)
		if w.Code != 401 {
			t.Fatal(w.Code, w.Body)
		}
	}
}
