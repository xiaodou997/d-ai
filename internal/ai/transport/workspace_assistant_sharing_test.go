package transport

import (
	"bytes"
	"context"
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

type assistantSharingStub struct {
	ports.AssistantSharing
	actor       domain.Actor
	id, version string
	mutation    ports.Mutation
	approve     bool
	state       ports.SubmissionState
	calls       int
}

func (s *assistantSharingStub) SetDistribution(_ context.Context, a domain.Actor, id string, _ ports.DistributionInput, m ports.Mutation) (ports.AssistantDistribution, error) {
	s.actor, s.id, s.mutation = a, id, m
	s.calls++
	return ports.AssistantDistribution{AssistantID: id}, nil
}
func (s *assistantSharingStub) RevokeVersion(_ context.Context, a domain.Actor, id, version string, m ports.Mutation) (ports.AssistantDistribution, error) {
	s.actor, s.id, s.version, s.mutation = a, id, version, m
	s.calls++
	return ports.AssistantDistribution{AssistantID: id}, nil
}
func (s *assistantSharingStub) SetOfficialSettings(_ context.Context, a domain.Actor, id string, in ports.OfficialSettingsInput, m ports.Mutation) (ports.OfficialAssistant, error) {
	s.actor, s.id, s.version, s.mutation = a, id, in.AcceptedVersionID, m
	s.calls++
	return ports.OfficialAssistant{ID: id}, nil
}
func (s *assistantSharingStub) Submit(_ context.Context, a domain.Actor, id string, m ports.Mutation) (ports.SubmissionView, error) {
	s.actor, s.id, s.mutation = a, id, m
	s.calls++
	return ports.SubmissionView{ID: id}, nil
}
func (s *assistantSharingStub) Withdraw(_ context.Context, a domain.Actor, id string, m ports.Mutation) (ports.SubmissionView, error) {
	s.actor, s.id, s.mutation = a, id, m
	s.calls++
	return ports.SubmissionView{ID: id}, nil
}
func (s *assistantSharingStub) Review(_ context.Context, a domain.Actor, id string, approve bool, _ ports.ReviewInput, m ports.Mutation) (ports.SubmissionView, error) {
	s.actor, s.id, s.approve, s.mutation = a, id, approve, m
	s.calls++
	return ports.SubmissionView{ID: id}, nil
}
func (s *assistantSharingStub) Submissions(_ context.Context, a domain.Actor, in ports.SubmissionQuery) (ports.Page[ports.SubmissionView], error) {
	s.actor, s.state = a, in.State
	s.calls++
	return ports.Page[ports.SubmissionView]{Items: []ports.SubmissionView{}}, nil
}

func TestAssistantSharingHTTPBindsIdentityRevisionAndDecision(t *testing.T) {
	const id = "49000000-0000-4000-8000-000000000001"
	const version = "49000000-0000-4000-8000-000000000002"
	mini := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	defer client.Close()
	recent := auth.NewRecentAuthService(client)
	for _, role := range []int{2, 3, 4} {
		claims := &auth.Claims{PrincipalType: "user", TokenUse: "access", SessionID: "session", UserID: "caller", UserType: role}
		prefix := "/api/v1/admin/workspace"
		if role == 3 {
			claims.TenantID = "tenant-a"
			prefix = "/api/v1/tenants/me/workspace"
		}
		if role == 4 {
			claims.TenantID = "tenant-a"
			prefix = "/api/v1/users/me/workspace"
		}
		deps := HTTPAuthDeps{TokenVerifier: workspaceIdentityVerifier{claims}, RecentAuth: recent}
		stub := &assistantSharingStub{}
		router, api := server.New(server.Options{Title: "test", Version: "test"})
		RegisterWorkspace(api, WorkspaceHTTPDeps{AdminAuth: deps, TenantAuth: deps, UserAuth: deps, AssistantSharing: stub})
		request := func(method, path, key, revision, body string) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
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
		method, path, body, revision := "POST", prefix+"/assistants/"+id+"/submissions", "", "5"
		if role == 2 {
			method, path, body = "PUT", prefix+"/assistants/"+id+"/distribution", `{"audience":"selected_tenants","tenant_ids":["tenant-a"]}`
		}
		if role == 3 {
			method, path, body, revision = "PUT", prefix+"/official-assistants/"+id+"/settings", `{"enabled":true,"accepted_version_id":"`+version+`"}`, "0"
		}
		if role != 4 {
			if w := request(method, path, "key", revision, body); w.Code != 401 || stub.calls != 0 {
				t.Fatalf("missing recent auth: %d %s", w.Code, w.Body)
			}
		}
		if err := recent.Mark(t.Context(), "caller", "session", "test"); err != nil {
			t.Fatal(err)
		}
		if w := request(method, path, "key", revision, body); w.Code != 200 {
			t.Fatalf("role %d: %d %s", role, w.Code, w.Body)
		}
		if stub.actor.UserID != "caller" || stub.actor.TenantID != claims.TenantID || stub.id != id || stub.mutation.IdempotencyKey != "key" {
			t.Fatalf("binding: %+v", stub)
		}
		if role == 3 && (stub.mutation.ExpectedRevision != 0 || stub.version != version) {
			t.Fatal("initial setting revision or version lost", stub)
		}
		if role != 3 && stub.mutation.ExpectedRevision != 5 {
			t.Fatal("revision lost", stub)
		}
		calls := stub.calls
		for _, bad := range [][2]string{{"", "5"}, {"key", ""}, {"key", "-1"}} {
			if w := request(method, path, bad[0], bad[1], body); w.Code != 422 {
				t.Fatalf("invalid headers: %d %s", w.Code, w.Body)
			}
		}
		if stub.calls != calls {
			t.Fatal("invalid request reached sharing port")
		}
		if role == 2 {
			if w := request("POST", prefix+"/assistants/"+id+"/versions/"+version+"/revoke", "revoke", "7", ""); w.Code != 200 || stub.version != version || stub.mutation.ExpectedRevision != 7 {
				t.Fatal("version revoke binding", w.Code, w.Body, stub)
			}
		} else {
			if w := request("GET", prefix+"/assistant-submissions?state=pending", "", "", ""); w.Code != 200 || stub.state != ports.SubmissionPending {
				t.Fatal("submission query", w.Code, w.Body)
			}
			if role == 3 {
				for _, decision := range []string{"approve", "reject"} {
					if w := request("POST", prefix+"/assistant-submissions/"+id+"/"+decision, "review", "2", `{"note":"reason","allow_copy":false}`); w.Code != 200 || stub.approve != (decision == "approve") || stub.id != id {
						t.Fatal("decision binding", w.Code, w.Body, stub)
					}
				}
			} else if w := request("POST", prefix+"/assistant-submissions/"+id+"/withdraw", "withdraw", "1", ""); w.Code != 200 || stub.id != id {
				t.Fatal("withdraw binding", w.Code, w.Body)
			}
		}
		wrong := "/api/v1/users/me/workspace/assistant-submissions"
		if role == 4 {
			wrong = "/api/v1/tenants/me/workspace/assistant-submissions"
		}
		if w := request(http.MethodGet, wrong, "", "", ""); w.Code != http.StatusForbidden {
			t.Fatal("wrong-role route admitted", w.Code, w.Body)
		}
		mini.FlushAll()
	}
}
