package transport

import (
	"context"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"net/http/httptest"
	"strings"
	"testing"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
	"xiaodou/dai/internal/auth"
	"xiaodou/dai/libs/go/server"
)

type retentionHTTPStub struct {
	ports.ImageRetention
	calls int
}

func (s *retentionHTTPStub) Get(context.Context, domain.Actor) (ports.ImageRetentionPolicy, error) {
	s.calls++
	return ports.ImageRetentionPolicy{Hours: 24}, nil
}
func (s *retentionHTTPStub) Update(_ context.Context, _ domain.Actor, p ports.ImageRetentionPolicy) (ports.ImageRetentionPolicy, error) {
	s.calls++
	return p, nil
}
func TestImageRetentionHTTPRequiresAdminAndRecentAuth(t *testing.T) {
	mini := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	defer client.Close()
	recent := auth.NewRecentAuthService(client)
	for _, role := range []int{1, 2, 3, 4} {
		mini.FlushAll()
		claims := &auth.Claims{PrincipalType: "user", TokenUse: "access", SessionID: "session", UserID: "caller", UserType: role}
		if role > 2 {
			claims.TenantID = "tenant"
		}
		stub := &retentionHTTPStub{}
		router, api := server.New(server.Options{Title: "test", Version: "test"})
		RegisterWorkspace(api, WorkspaceHTTPDeps{AdminAuth: HTTPAuthDeps{TokenVerifier: workspaceIdentityVerifier{claims}, RecentAuth: recent}, ImageRetention: stub})
		request := func(method, body string, login bool) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, "/api/v1/admin/workspace/image-retention", strings.NewReader(body))
			if login {
				r.Header.Set("Authorization", "Bearer verified")
			}
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			return w
		}
		if w := request("GET", "", false); w.Code != 401 {
			t.Fatal("anonymous policy read", w.Code)
		}
		w := request("GET", "", true)
		if role > 2 {
			if w.Code != 403 || stub.calls != 0 {
				t.Fatal(role, w.Code)
			}
			continue
		}
		if w.Code != 200 {
			t.Fatal(role, w.Code, w.Body)
		}
		if w = request("PUT", `{"hours":48}`, true); w.Code != 401 {
			t.Fatal("missing recent auth", w.Code)
		}
		if e := recent.Mark(t.Context(), "caller", "session", "test"); e != nil {
			t.Fatal(e)
		}
		if w = request("PUT", `{"hours":48}`, true); w.Code != 200 || !strings.Contains(w.Body.String(), "48") {
			t.Fatal(role, w.Code, w.Body)
		}
		if w = request("PUT", `{"hours":0}`, true); w.Code < 400 {
			t.Fatal("unlimited policy", w.Code)
		}
	}
}
