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

type assetHTTPStub struct {
	ports.AssetLibrary
	actor                       domain.Actor
	data                        []byte
	name, typ, key, variant, id string
}

func (s *assetHTTPStub) Upload(_ context.Context, a domain.Actor, name, typ string, data []byte, m ports.Mutation) (ports.FileView, error) {
	s.actor = a
	s.data = data
	s.name = name
	s.typ = typ
	s.key = m.IdempotencyKey
	return ports.FileView{ID: "51000000-0000-4000-8000-000000000001", State: "pending"}, nil
}
func (s *assetHTTPStub) Read(_ context.Context, a domain.Actor, id string, variant string) (ports.FileContent, error) {
	s.actor = a
	s.variant = variant
	s.id = id
	return ports.FileContent{Name: "cat.png", ContentType: "image/png", Data: []byte("exact binary bytes")}, nil
}
func TestWorkspaceAssetHTTPRawUploadAndAuthenticatedContent(t *testing.T) {
	for _, role := range []int{1, 2, 3, 4} {
		claims := &auth.Claims{PrincipalType: "user", TokenUse: "access", SessionID: "session", UserID: "caller", TenantID: "tenant", UserType: role}
		deps := HTTPAuthDeps{TokenVerifier: workspaceIdentityVerifier{claims}}
		stub := &assetHTTPStub{}
		router, api := server.New(server.Options{Title: "test", Version: "test"})
		RegisterWorkspace(api, WorkspaceHTTPDeps{UserAuth: deps, TenantAuth: deps, AssetLibrary: stub})
		prefix := "/api/v1/users/me/workspace"
		if role == 3 {
			prefix = "/api/v1/tenants/me/workspace"
		}
		r := httptest.NewRequest("POST", prefix+"/files", strings.NewReader("plain text"))
		r.Header.Set("Authorization", "Bearer verified")
		r.Header.Set("Content-Type", "text/plain")
		r.Header.Set("X-File-Name", "%E7%AC%94%E8%AE%B0%20100%25.txt")
		r.Header.Set("Idempotency-Key", "upload-key")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if role < 3 {
			if w.Code != 403 {
				t.Fatal(role, w.Code, w.Body)
			}
			continue
		}
		if w.Code != 202 || string(stub.data) != "plain text" || stub.key != "upload-key" || stub.name != "笔记 100%.txt" || stub.typ != "text/plain" || int(stub.actor.Role) != role {
			t.Fatal(role, w.Code, w.Body, stub)
		}
		r = httptest.NewRequest("GET", prefix+"/files/51000000-0000-4000-8000-000000000001/content?variant=preview", nil)
		r.Header.Set("Authorization", "Bearer verified")
		w = httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != 200 || w.Body.String() != "exact binary bytes" || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("X-Content-Type-Options") != "nosniff" || stub.variant != "preview" || stub.id != "51000000-0000-4000-8000-000000000001" {
			t.Fatal(w.Code, w.Header(), w.Body)
		}
		r.Header.Del("Authorization")
		w = httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != 401 {
			t.Fatal("unauthenticated content", w.Code)
		}
	}
}
