package transport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"xiaodou/dai/internal/ai/accesscheck"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/auth"
	"xiaodou/dai/libs/go/server"
)

type accessCheckSpy struct{ got accesscheck.Query }

func (s *accessCheckSpy) Check(_ context.Context, q accesscheck.Query) (accesscheck.UserAccessReport, error) {
	s.got = q
	if q.UserID == "missing" {
		return accesscheck.UserAccessReport{}, domain.ErrNotFound
	}
	return accesscheck.UserAccessReport{UserID: q.UserID, TenantID: q.TenantID}, nil
}

func TestUserAccessCheckScope(t *testing.T) {
	const admin = "/api/v1/admin/tenants/target/users/"
	const tenant = "/api/v1/tenants/me/users/"
	for _, tc := range []struct {
		role     int
		path, id string
		status   int
		scope    string
	}{
		{1, admin, "client", 200, "target"}, {2, admin, "client", 200, "target"},
		{3, tenant, "client", 200, "own"}, {3, admin, "client", 403, ""}, {4, tenant, "client", 403, ""}, {4, admin, "client", 403, ""}, {2, tenant, "client", 403, ""}, {3, tenant, "missing", 404, "own"},
	} {
		spy := &accessCheckSpy{}
		router, api := server.New(server.Options{Title: "check", Version: "test"})
		registerAccessCheck(api, UsageHTTPDeps{Access: spy, Auth: HTTPAuthDeps{TokenVerifier: workspaceIdentityVerifier{claims: &auth.Claims{PrincipalType: "user", TokenUse: "access", SessionID: "s", UserType: tc.role, TenantID: "own", UserID: "op"}}}})
		req := httptest.NewRequest(http.MethodGet, tc.path+tc.id+"/access-check?tenant_id=wrong&user_id=wrong&group_id=g&model=test-model&kind=image", nil)
		req.Header.Set("Authorization", "Bearer valid")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != tc.status || spy.got.TenantID != tc.scope {
			t.Fatalf("%+v status=%d query=%+v %s", tc, rec.Code, spy.got, rec.Body.String())
		}
		if rec.Code == 200 && (rec.Header().Get("Cache-Control") != "private, no-store" || spy.got.UserID != tc.id || spy.got.Model != "test-model" || spy.got.GroupID != "g" || spy.got.Kind != "image") {
			t.Fatalf("missing scope or parameters %+v", spy.got)
		}
	}
}
