package transport

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"xiaodou/dai/internal/ai/core/identity"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace"
	workspaceapp "xiaodou/dai/internal/ai/workspace/application"
	workspacedomain "xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/auth"
	"xiaodou/dai/libs/go/server"
)

type workspaceIdentityVerifier struct{ claims *auth.Claims }

func (v workspaceIdentityVerifier) ParseToken(context.Context, string) (*auth.Claims, error) {
	return v.claims, nil
}

func TestWorkspaceHTTPDerivesOwnerFromVerifiedIdentity(t *testing.T) {
	for _, tc := range []struct {
		name      string
		role      int
		tenantID  string
		scope     identity.Scope
		prefix    string
		status    int
		delegated bool
	}{
		{"customer", 4, "tenant-a", identity.ScopeUser, "users", 200, false},
		{"tenant", 3, "tenant-a", identity.ScopeTenant, "tenants", 200, false},
		{"customer cannot select tenant scope", 4, "tenant-a", identity.ScopeTenant, "tenants", 403, false},
		{"tenant cannot select user scope", 3, "tenant-a", identity.ScopeUser, "users", 403, false},
		{"platform", 2, "", identity.ScopeUser, "users", 403, false},
		{"super", 1, "", identity.ScopeUser, "users", 403, false},
		{"missing tenant", 4, "", identity.ScopeUser, "users", 403, false},
		{"operations identity", 3, "tenant-a", identity.ScopeTenant, "tenants", 403, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := &auth.Claims{PrincipalType: "user", TokenUse: "access", SessionID: "session", UserID: "caller", TenantID: tc.tenantID, UserType: tc.role, TenantOperations: tc.delegated}
			authDeps := HTTPAuthDeps{TokenVerifier: workspaceIdentityVerifier{claims}}
			models := &workspaceModelReaderStub{}
			router, api := server.New(server.Options{Title: "test", Version: "test"})
			RegisterWorkspace(api, WorkspaceHTTPDeps{UserAuth: authDeps, TenantAuth: authDeps, WorkspaceModels: models})
			request := httptest.NewRequest(http.MethodGet, "/api/v1/"+tc.prefix+"/me/workspace/chat/models?tenant_id=other&user_id=victim&owner_scope=platform", nil)
			request.Header.Set("Authorization", "Bearer verified")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != tc.status {
				t.Fatalf("status %d: %s", response.Code, response.Body.String())
			}
			if tc.status == http.StatusOK {
				want := workspace.Owner{Scope: tc.scope, TenantID: tc.tenantID}
				if tc.scope == identity.ScopeUser {
					want.UserID = claims.UserID
				}
				if models.owner != want {
					t.Fatalf("caller changed scope: got %+v want %+v", models.owner, want)
				}
			} else if models.owner != (workspace.Owner{}) {
				t.Fatal("denied request reached query port")
			}
		})
	}
}

func TestWorkspaceOwnerRejectsDelegatedOrMissingIdentityWithoutMiddleware(t *testing.T) {
	for _, claims := range []*auth.Claims{
		nil,
		{UserType: 4, TenantID: "tenant", UserID: ""},
		{UserType: 4, TenantID: "tenant", UserID: "user", OperatorID: "admin"},
		{UserType: 4, TenantID: "tenant", UserID: "user", OperatorUserType: 2},
		{UserType: 260, TenantID: "tenant", UserID: "user"},
	} {
		ctx := context.WithValue(t.Context(), authClaimsContextKey{}, claims)
		if _, err := workspaceOwnerFromContext(ctx, identity.ScopeUser); err == nil {
			t.Fatalf("invalid identity accepted: %+v", claims)
		}
	}
}

func TestWorkspaceAuthorizationErrorsUsePrivateSafeHTTPResponses(t *testing.T) {
	resource := workspacedomain.Resource{ID: "private-secret-id", Kind: workspacedomain.KindProject, State: workspacedomain.StateActive, Owner: workspacedomain.Ownership{Scope: identity.ScopeUser, TenantID: "tenant-a", UserID: "owner"}}
	for _, actor := range []workspacedomain.Actor{
		{UserID: "peer", TenantID: "tenant-a", Role: workspacedomain.RoleCustomer},
		{UserID: "owner", TenantID: "tenant-b", Role: workspacedomain.RoleCustomer},
		{UserID: "admin", Role: workspacedomain.RolePlatformAdmin},
		{UserID: "super", Role: workspacedomain.RoleSuperAdmin},
	} {
		err := workspaceapp.AuthorizeOwned(actor, workspaceapp.ActionRead, resource)
		if !errors.Is(err, aierrors.ErrNotFound) {
			t.Fatal(err)
		}
		mapped := mapServiceError(err)
		status, ok := mapped.(interface{ GetStatus() int })
		if !ok || status.GetStatus() != 404 {
			t.Fatal(mapped)
		}
		encoded, err := json.Marshal(mapped)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{resource.ID, resource.Owner.UserID, resource.Owner.TenantID} {
			if strings.Contains(string(encoded), secret) {
				t.Fatalf("error leaked private resource: %s", encoded)
			}
		}
	}
	for _, tc := range []struct {
		err    error
		status int
	}{{aierrors.ErrForbidden, 403}, {aierrors.ErrConflict, 409}} {
		mapped := mapServiceError(tc.err).(interface{ GetStatus() int })
		if mapped.GetStatus() != tc.status {
			t.Fatalf("status %d want %d", mapped.GetStatus(), tc.status)
		}
	}
}
