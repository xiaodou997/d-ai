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

type presentationHTTPStub struct {
	ports.PresentationLibrary
	actor    domain.Actor
	mutation ports.Mutation
	calls    int
}

func (s *presentationHTTPStub) SavePresentation(_ context.Context, a domain.Actor, id string, in ports.PresentationWrite, m ports.Mutation) (ports.PresentationSummary, error) {
	s.actor = a
	s.mutation = m
	s.calls++
	return ports.PresentationSummary{ID: id, Revision: 2}, nil
}
func TestPresentationHTTPIdentityRevisionAndPrivateCache(t *testing.T) {
	for _, role := range []int{1, 2, 3, 4} {
		s := &presentationHTTPStub{}
		claims := &auth.Claims{PrincipalType: "user", TokenUse: "access", SessionID: "session", UserID: "caller", TenantID: "tenant", UserType: role}
		router, api := server.New(server.Options{Title: "test", Version: "test"})
		RegisterWorkspace(api, WorkspaceHTTPDeps{UserAuth: HTTPAuthDeps{TokenVerifier: workspaceIdentityVerifier{claims}}, PresentationLibrary: s})
		req := func(body, rev string) *httptest.ResponseRecorder {
			r := httptest.NewRequest("PUT", "/api/v1/users/me/workspace/presentations/55000000-0000-4000-8000-000000000001", strings.NewReader(body))
			r.Header.Set("Authorization", "Bearer verified")
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Idempotency-Key", "save")
			if rev != "" {
				r.Header.Set("X-Expected-Revision", rev)
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			return w
		}
		w := req(`{"document":"{}"}`, "1")
		if role != 4 {
			if w.Code != 403 || s.calls != 0 {
				t.Fatal("wrong role admitted", role, w.Code)
			}
			continue
		}
		if w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" || s.actor.UserID != "caller" || s.actor.TenantID != "tenant" || s.mutation.ExpectedRevision != 1 || s.mutation.IdempotencyKey != "save" {
			t.Fatal(w.Code, w.Body, s)
		}
		for _, in := range []struct{ body, revision string }{{`{"document":"{}"}`, ""}, {`{"document":"{}","user_id":"foreign"}`, "1"}, {`{"document":"{}"}`, "0"}} {
			if w = req(in.body, in.revision); w.Code < 400 || s.calls != 1 {
				t.Fatal("invalid request reached service", w.Code, w.Body)
			}
		}
	}
}
