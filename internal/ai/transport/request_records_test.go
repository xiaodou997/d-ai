package transport

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/redis/go-redis/v9"

	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/auth"
	"xiaodou/dai/libs/go/server"
)

func TestRecordScopesCannotBeOverriddenByQuery(t *testing.T) {
	for _, tc := range []struct {
		role           int
		tenant, user   string
		admin, endUser bool
	}{
		{1, "foreign-tenant", "foreign-user", true, false},
		{2, "foreign-tenant", "foreign-user", true, false},
		{3, "own-tenant", "foreign-user", false, false},
		{4, "own-tenant", "own-user", false, true},
	} {
		ctx := context.WithValue(context.Background(), authClaimsContextKey{}, &auth.Claims{UserType: tc.role, TenantID: "own-tenant", UserID: "own-user"})
		scope, err := recordScope(ctx, "foreign-tenant", "foreign-user")
		if err != nil {
			t.Fatal(err)
		}
		if scope.TenantID != tc.tenant || scope.UserID != tc.user || scope.Admin != tc.admin || scope.EndUser != tc.endUser {
			t.Fatalf("role %d scope=%+v", tc.role, scope)
		}
	}
	if _, err := recordScope(context.Background(), "", ""); err == nil {
		t.Fatal("anonymous records scope accepted")
	}
}

func TestSettlementFilterRequiresPlatformRole(t *testing.T) {
	for _, role := range []int{1, 2, 3, 4} {
		ctx := context.WithValue(t.Context(), authClaimsContextKey{}, &auth.Claims{UserType: role, TenantID: "tenant", UserID: "user"})
		q, err := recordQuery(ctx, &recordListInput{SettlementFilter: "charged_interrupted"}, "settlements")
		if role <= 2 {
			if err != nil || q.SettlementFilter != "charged_interrupted" || !q.Admin {
				t.Fatalf("role %d: %+v %v", role, q, err)
			}
		} else if err == nil {
			t.Fatalf("role %d read admin settlement filters", role)
		}
	}
}

func TestDiagnosticRecordFiltersRequirePlatformRole(t *testing.T) {
	in := &recordListInput{ErrorCode: "insufficient_balance", ErrorStage: "balance_gate", UpstreamAttempt: "not_attempted"}
	for _, role := range []int{1, 3, 4} {
		ctx := context.WithValue(t.Context(), authClaimsContextKey{}, &auth.Claims{UserType: role, TenantID: "tenant", UserID: "user"})
		got, err := recordQuery(ctx, in, "errors")
		if role == 1 {
			if err != nil || got.ErrorCode != in.ErrorCode || got.ErrorStage != in.ErrorStage || got.UpstreamAttempt != in.UpstreamAttempt {
				t.Fatalf("missing platform filters: %+v, %v", got, err)
			}
		} else if err == nil {
			t.Fatalf("role %d can filter platform diagnostics", role)
		}
	}
}
func TestLegacyRequestListRoutesAreRemoved(t *testing.T) {
	router, api := server.New(server.Options{Title: "test", Version: "test"})
	RegisterUsage(api, UsageHTTPDeps{})
	for _, path := range []string{"/api/v1/usage-logs", "/api/v1/usage-logs/old", "/api/v1/user-usage-logs", "/api/v1/tenants/me/usage-logs"} {
		if got := performUsageRequest(router, path).Code; got != http.StatusNotFound {
			t.Fatalf("legacy request contract survived %s %d", path, got)
		}
	}
}

func TestRecordQuerySearchKeepsScopeAndTrimsNames(t *testing.T) {
	ctx := context.WithValue(context.Background(), authClaimsContextKey{}, &auth.Claims{UserType: 4, TenantID: "own-tenant", UserID: "own-user"})
	q, err := recordQuery(ctx, &recordListInput{RequestID: " request-123 ", TenantID: "foreign", UserID: "foreign", TenantName: " Acme ", UserName: " Alice ", Group: " premium ", APIKeyName: " production ", Model: " model-id ", From: "2026-09-01T00:00:00+08:00", To: "2026-10-01T00:00:00+08:00"}, "requests")
	if err != nil {
		t.Fatal(err)
	}
	if q.RequestID != "request-123" || q.TenantID != "own-tenant" || q.UserID != "own-user" || !q.EndUser || q.TenantName != "Acme" || q.UserName != "Alice" || q.Group != "premium" || q.APIKeyName != "production" || q.Model != "model-id" {
		t.Fatalf("query=%+v", q)
	}
	if q.From == nil || q.To == nil || !q.From.Before(*q.To) {
		t.Fatalf("invalid time window: %+v", q)
	}
}

type debugRecordsStub struct {
	debugPayloadCalls int
}

func (s *debugRecordsStub) Records(context.Context, domain.RecordQuery) (domain.RecordPage, error) {
	return domain.RecordPage{}, nil
}

func (s *debugRecordsStub) Record(context.Context, domain.RecordScope, string) (domain.RequestRecord, error) {
	return domain.RequestRecord{}, nil
}

func (s *debugRecordsStub) RecordSummary(context.Context, domain.RecordQuery) (domain.RecordSummary, error) {
	return domain.RecordSummary{}, nil
}

func (s *debugRecordsStub) UsageOverview(context.Context, domain.UsageOverviewQuery) (domain.UsageOverview, error) {
	return domain.UsageOverview{}, nil
}

func (s *debugRecordsStub) Refund(context.Context, string, string, string) error {
	return nil
}

func (s *debugRecordsStub) StartDebug(context.Context, domain.DebugSessionInput, string) (domain.DebugSession, error) {
	return domain.DebugSession{}, nil
}

func (s *debugRecordsStub) DebugPayload(context.Context, string) (json.RawMessage, error) {
	s.debugPayloadCalls++
	return json.RawMessage(`{"request":"safe"}`), nil
}

func TestDebugPayloadRequiresRecentAuthentication(t *testing.T) {
	mini := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	recent := auth.NewRecentAuthService(client)
	records := &debugRecordsStub{}

	_, api := humatest.New(t)
	registerRecordDebug(api, UsageHTTPDeps{
		Records: records,
		Auth: HTTPAuthDeps{
			TokenVerifier: platformAuthTokenVerifierStub{},
			RecentAuth:    recent,
		},
	})
	authorization := "Authorization: Bearer token"

	response := api.Get("/api/v2/requests/request-1/debug", authorization)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("debug payload without recent auth status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
	if records.debugPayloadCalls != 0 {
		t.Fatal("debug payload handler ran before recent authentication")
	}

	if err := recent.Mark(context.Background(), "admin-1", "session-1", "test"); err != nil {
		t.Fatal(err)
	}
	response = api.Get("/api/v2/requests/request-1/debug", authorization)
	if response.Code != http.StatusForbidden {
		t.Fatalf("recent auth must not substitute consent: %d %s", response.Code, response.Body.String())
	}
	if records.debugPayloadCalls != 0 {
		t.Fatal("legacy reader called")
	}
	response = api.Post("/api/v2/request-debug-sessions", strings.NewReader(`{"tenant_id":"t","api_key_id":"","model":"","hours":1}`), authorization, "Content-Type: application/json")
	if response.Code != http.StatusGone {
		t.Fatalf("legacy capture: %d", response.Code)
	}

}

func TestUsageOverviewScopeAndBounds(t *testing.T) {
	input := usageOverviewInput{From: "2026-12-21T00:00:00+08:00", To: "2026-12-28T00:00:00+08:00", TimeZone: "Asia/Shanghai", Source: " web_chat "}
	for _, role := range []int{1, 2, 3, 4} {
		ctx := context.WithValue(t.Context(), authClaimsContextKey{}, &auth.Claims{UserType: role, TenantID: "t", UserID: "me"})
		got, err := usageOverviewQuery(ctx, &input)
		if role < 3 {
			if err == nil {
				t.Fatalf("role %d accepted", role)
			}
			continue
		}
		if err != nil || got.TenantID != "t" || (role == 4 && (got.UserID != "me" || !got.EndUser)) ||
			(role == 3 && (got.UserID != "" || got.EndUser)) || got.Source != "web_chat" {
			t.Fatalf("%d %+v %v", role, got, err)
		}
		for _, field := range []string{"empty", "backwards", "large", "unknown-zone", "local"} {
			inv := input
			switch field {
			case "empty":
				inv.From = ""
			case "backwards":
				inv.From = input.To
			case "large":
				inv.From = "2025-12-01T00:00:00Z"
			case "unknown-zone":
				inv.TimeZone = "Not/A_Zone"
			case "local":
				inv.TimeZone = "Local"
			}
			if _, err := usageOverviewQuery(ctx, &inv); err == nil {
				t.Fatalf("invalid %s accepted", field)
			}
		}
	}
}

func TestRefundTimeScopeAndWindow(t *testing.T) {
	in := recordListInput{TimeBasis: "refunded_at", From: "2026-12-01T00:00:00+08:00", To: "2026-12-02T00:00:00+08:00", TenantID: "other"}
	for _, role := range []int{1, 2, 3, 4} {
		ctx := context.WithValue(t.Context(), authClaimsContextKey{}, &auth.Claims{UserType: role, TenantID: "own", UserID: "user"})
		for _, kind := range []string{"settlements", "summary", "requests", "errors"} {
			q, err := recordQuery(ctx, &in, kind)
			if role == 4 || kind == "requests" || kind == "errors" {
				if err == nil {
					t.Fatalf("unexpected access %d %s", role, kind)
				}
			} else if err != nil || !q.ByRefundTime || role == 3 && q.TenantID != "own" {
				t.Fatalf("%d %s %+v %v", role, kind, q, err)
			}
		}
	}
	ctx := context.WithValue(t.Context(), authClaimsContextKey{}, &auth.Claims{UserType: 1})
	for _, to := range []string{"", "2026-12-01T00:00:00+08:00", "2027-06-01T00:00:00+08:00"} {
		bad := in
		bad.To = to
		if _, err := recordQuery(ctx, &bad, "settlements"); err == nil {
			t.Fatalf("invalid end %s accepted", to)
		}
	}
}
