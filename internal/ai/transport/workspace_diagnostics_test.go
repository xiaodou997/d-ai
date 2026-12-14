package transport

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
	"xiaodou/dai/internal/auth"
	"xiaodou/dai/libs/go/server"
)

type diagnosticHTTPStub struct {
	ports.DiagnosticLibrary
	actor          domain.Actor
	mutation       ports.Mutation
	consent        ports.DiagnosticConsent
	grant, request string
	calls          int
}

func (s *diagnosticHTTPStub) Create(_ context.Context, a domain.Actor, in ports.DiagnosticConsent, m ports.Mutation) (ports.DiagnosticGrantView, error) {
	s.actor = a
	s.consent = in
	s.mutation = m
	s.calls++
	return ports.DiagnosticGrantView{ID: "54000000-0000-4000-8000-000000000001", DiagnosticConsent: in}, nil
}
func (s *diagnosticHTTPStub) Revoke(_ context.Context, a domain.Actor, id string, m ports.Mutation) (ports.DiagnosticGrantView, error) {
	s.actor = a
	s.grant = id
	s.mutation = m
	s.calls++
	return ports.DiagnosticGrantView{ID: id}, nil
}
func (s *diagnosticHTTPStub) Content(_ context.Context, a domain.Actor, id string) (ports.DiagnosticContent, error) {
	s.actor = a
	s.grant = id
	s.calls++
	return ports.DiagnosticContent{GrantID: id, Content: json.RawMessage(`{"text":"consented"}`)}, nil
}
func (s *diagnosticHTTPStub) RequestPayload(_ context.Context, a domain.Actor, id, request string) (json.RawMessage, error) {
	s.actor = a
	s.grant = id
	s.request = request
	s.calls++
	return json.RawMessage(`{"request":"consented"}`), nil
}
func TestDiagnosticHTTPRequiresOwnerAndRecentAdminIdentity(t *testing.T) {
	const id = "54000000-0000-4000-8000-000000000001"
	mini := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	recent := auth.NewRecentAuthService(client)
	claims := &auth.Claims{PrincipalType: "user", TokenUse: "access", SessionID: "session", UserID: "owner", TenantID: "tenant", UserType: 4}
	deps := HTTPAuthDeps{TokenVerifier: workspaceIdentityVerifier{claims}, RecentAuth: recent}
	stub := &diagnosticHTTPStub{}
	router, api := server.New(server.Options{Title: "test", Version: "test"})
	RegisterWorkspace(api, WorkspaceHTTPDeps{UserAuth: deps, TenantAuth: deps, AdminAuth: deps, Diagnostics: stub})
	registerRecordDebug(api, UsageHTTPDeps{Auth: deps, Diagnostics: stub})
	request := func(method, path, body string, headers ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer verified")
		req.Header.Set("Content-Type", "application/json")
		for i := 0; i < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	body := `{"target_kind":"thread","target_id":"` + id + `","admin_id":"admin","purpose":"排查响应"}`
	w := request("POST", "/api/v1/users/me/workspace/diagnostic-grants", body, "Idempotency-Key", "create")
	if w.Code != 200 || stub.actor.UserID != "owner" || stub.consent.Minutes != 30 || stub.mutation.IdempotencyKey != "create" {
		t.Fatal(w.Code, w.Body, stub)
	}
	for _, bad := range []string{strings.Replace(body, "thread", "unknown", 1), strings.TrimSuffix(body, "}") + `,"tenant_id":"other"}`, strings.TrimSuffix(body, "}") + `,"minutes":61}`} {
		before := stub.calls
		w = request("POST", "/api/v1/users/me/workspace/diagnostic-grants", bad, "Idempotency-Key", "bad")
		if w.Code < 400 || stub.calls != before {
			t.Fatal(w.Code, w.Body)
		}
	}
	w = request("POST", "/api/v1/users/me/workspace/diagnostic-grants/"+id+"/revoke", "", "Idempotency-Key", "revoke", "X-Expected-Revision", "7")
	if w.Code != 200 || stub.grant != id || stub.mutation.ExpectedRevision != 7 {
		t.Fatal(w.Code, w.Body, stub)
	}
	claims.UserType = 2
	claims.UserID = "admin"
	claims.TenantID = ""
	w = request("POST", "/api/v1/users/me/workspace/diagnostic-grants", body, "Idempotency-Key", "admin-create")
	if w.Code != 403 {
		t.Fatal(w.Code, w.Body)
	}
	path := "/api/v1/admin/workspace/diagnostic-grants/" + id + "/content"
	before := stub.calls
	w = request("GET", path, "")
	if w.Code != 401 || stub.calls != before {
		t.Fatal(w.Code, w.Body)
	}
	if e := recent.Mark(t.Context(), "admin", "session", "test"); e != nil {
		t.Fatal(e)
	}
	w = request("GET", path, "")
	if w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" || stub.actor.UserID != "admin" || stub.grant != id {
		t.Fatal(w.Code, w.Header(), w.Body)
	}
	w = request("GET", "/api/v2/requests/request-1/debug?grant_id="+id, "")
	if w.Code != 200 || stub.request != "request-1" || stub.grant != id {
		t.Fatal(w.Code, w.Body)
	}
	claims.UserType = 3
	claims.UserID = "tenant"
	claims.TenantID = "tenant"
	claims.TenantOperations = true
	before = stub.calls
	w = request("POST", "/api/v1/tenants/me/workspace/diagnostic-grants", body, "Idempotency-Key", "delegated")
	if w.Code != http.StatusForbidden || stub.calls != before {
		t.Fatal(w.Code, w.Body)
	}
}
