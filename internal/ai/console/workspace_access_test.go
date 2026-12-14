package console

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"
	"xiaodou/dai/internal/auth"
)

type workspaceAccessVerifier struct{ claims *auth.Claims }

func (v workspaceAccessVerifier) ParseToken(context.Context, string) (*auth.Claims, error) {
	return v.claims, nil
}

func TestAssistantRuntimeRoutesRequireDirectJWTIdentity(t *testing.T) {
	for _, role := range []int{0, 1, 2, 3} {
		claims := &auth.Claims{PrincipalType: "user", TokenUse: "access", SessionID: "session", CredentialVersion: 1, UserType: role, UserID: "actor"}
		if role == 3 {
			claims.TenantID = "tenant"
			claims.TenantOperations = true
			claims.OperatorID = "admin"
		}
		c := New(Deps{Logger: zap.NewNop(), TokenVerifier: workspaceAccessVerifier{claims}})
		router := chi.NewRouter()
		c.Routes(router)
		for _, route := range []struct{ method, path string }{
			{"POST", "/runtime/v1/chat/sessions/00000000-0000-4000-8000-000000000001/tasks"},
			{"GET", "/runtime/v1/chat/sessions/00000000-0000-4000-8000-000000000001/tasks/00000000-0000-4000-8000-000000000002"},
			{"GET", "/runtime/v1/chat/sessions/00000000-0000-4000-8000-000000000001/tasks/00000000-0000-4000-8000-000000000002/events"},
		} {
			r := httptest.NewRequest(route.method, route.path, nil)
			if role != 0 {
				r.Header.Set("Authorization", "Bearer verified")
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			want := http.StatusForbidden
			if role == 0 {
				want = http.StatusUnauthorized
			}
			if w.Code != want {
				t.Fatalf("role=%d route=%s code=%d body=%s", role, route.path, w.Code, w.Body)
			}
		}
	}
}

func TestWebRuntimeRequiresDirectContentOwnerIdentity(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		role                   int
		tenant, user, operator string
		delegated              bool
		allowed                bool
	}{
		{"customer", 4, "tenant", "user", "", false, true},
		{"tenant", 3, "tenant", "tenant-account", "", false, true},
		{"super", 1, "", "admin", "", false, false},
		{"platform", 2, "", "admin", "", false, false},
		{"missing tenant", 4, "", "user", "", false, false},
		{"missing user", 4, "tenant", "", "", false, false},
		{"operations", 3, "tenant", "admin", "admin", true, false},
		{"operator without flag", 3, "tenant", "admin", "admin", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := &auth.Claims{PrincipalType: "user", TokenUse: "access", SessionID: "session", CredentialVersion: 1, UserType: tc.role, TenantID: tc.tenant, UserID: tc.user, OperatorID: tc.operator, TenantOperations: tc.delegated}
			console := New(Deps{Logger: zap.NewNop(), TokenVerifier: workspaceAccessVerifier{claims}})
			request := httptest.NewRequest(http.MethodPost, "/runtime/v1/images/tasks", nil)
			request.Header.Set("Authorization", "Bearer verified")
			response := httptest.NewRecorder()
			subject, ok := console.consoleRuntimeSubject(response, request)
			if ok != tc.allowed {
				t.Fatalf("allowed %v, response %d %s", ok, response.Code, response.Body.String())
			}
			if !ok {
				if response.Code != http.StatusForbidden || subject != nil {
					t.Fatal("denied identity returned runtime subject")
				}
				return
			}
			if subject.TenantID != tc.tenant || subject.JWTAuthUserID != tc.user || subject.JWTAuthUserType != tc.role {
				t.Fatalf("subject = %+v", subject)
			}
			if tc.role == 3 && subject.UserID != "" {
				t.Fatal("tenant account ID must not become end-user ownership")
			}
			if tc.role == 4 && subject.UserID != tc.user {
				t.Fatal("customer owner lost")
			}
		})
	}
}
