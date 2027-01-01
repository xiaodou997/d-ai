package gateway

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"xiaodou/dai/internal/ai/commercial"
	"xiaodou/dai/internal/ai/core/catalog"
	"xiaodou/dai/internal/ai/core/identity"
	"xiaodou/dai/internal/ai/core/runtime"
	"xiaodou/dai/internal/ai/core/surface"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/serving"
	"xiaodou/dai/internal/ai/subscription"
)

type limitedGroup struct{ commercial.Repository }

func (limitedGroup) ListGroups(context.Context, string) ([]commercial.Group, error) {
	return []commercial.Group{{ID: "g1", Name: "test", DefaultUserMultiplier: 1, Status: commercial.StatusActive, AllowProtocolConversion: true}}, nil
}
func (limitedGroup) LoadDispatchData(context.Context, string, []string) (commercial.DispatchData, error) {
	return commercial.DispatchData{Rules: map[string][]commercial.DispatchRule{"g1": {{ID: "r", ClientSurface: surface.AnthropicMessages, MatchType: commercial.DispatchMatchExact, MatchValue: "locked[1m]", TargetModelID: "blocked", Status: commercial.StatusActive}}}}, nil
}

type messagesPlanner struct {
	calls         []runtime.Request
	native, exact bool
}

func (p *messagesPlanner) Resolve(ctx context.Context, s identity.Subject, req runtime.Request) (runtime.RoutePlan, error) {
	p.calls = append(p.calls, req)
	plan, err := runtime.NewPlanner(commercial.NewService(limitedGroup{})).Plan(ctx, s, req)
	if err != nil {
		return runtime.RoutePlan{}, err
	}
	m := plan.Options[0].ResolvedModelID
	if !p.exact && strings.HasSuffix(m, "]") {
		return runtime.RoutePlan{}, &runtime.NoRouteError{Rejections: []runtime.RejectedTarget{{Code: runtime.RejectionModelBindingMissing}}}
	}
	target := plannedDirectTarget("r", "g1", 0, "target")
	target.Group.Group.AllowProtocolConversion = true
	target.ModelID = m
	target.Binding.ModelBinding.UpstreamModelName = "mapped-" + m
	if p.native {
		target.Binding.ModelBinding.RequestSurface = surface.AnthropicMessages
	}
	return runtime.RoutePlan{Candidates: []runtime.PlannedTarget{target}}, nil
}

func TestMessagesAliasIsAFallbackNotAnAuthorizationShortcut(t *testing.T) {
	for _, tc := range []struct {
		name, model, allowed, want string
		calls                      int
		native, exact              bool
	}{
		{"allowlist", "example[1m]", "example", "example", 2, false, false},
		{"repeated", "example[1m][1M]", "", "example", 2, false, false},
		{"native exact", "example[1m]", "", "example[1m]", 1, true, true},
		{"native not aliased", "example[1m]", "", "", 2, true, false},
		{"embedded", "example[1m]-preview", "", "example[1m]-preview", 1, false, false},
		{"empty prefix", "[1m]", "", "", 1, false, false},
		{"missing grant", "example[1m]", "unrelated", "", 2, false, false},
		{"explicit mapping", "locked[1m]", "locked", "", 1, false, false},
		{"restricted", "other", "example", "", 1, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			subject := &identity.Subject{TenantID: "t"}
			if tc.allowed != "" {
				subject.AllowedModels = []string{tc.allowed}
			}
			planner := &messagesPlanner{native: tc.native, exact: tc.exact}
			req := &serving.Request{
				Subject: subject, RuntimeCapability: catalog.CapabilityChat, CapabilityType: domain.CapabilityChat,
				ClientProtocol: domain.ProtocolAnthropicMessages, ClientPath: "/v1/messages",
				RequestedModel: tc.model, ModelCode: tc.model, BillingSource: subscription.BillingSourceSubscription,
				SubscriptionGroupQuotaDebitMultipliers: map[string]float64{"g1": 1.5},
			}
			got, err := NewRuntimeRouteSelector(planner, nil).SelectCandidates(context.Background(), req)
			if len(planner.calls) != tc.calls || req.RequestedModel != tc.model || req.BillingSource != subscription.BillingSourceSubscription {
				t.Fatalf("calls=%d err=%v", len(planner.calls), err)
			}
			for _, call := range planner.calls {
				if len(call.AllowedGroupIDs) != 1 || call.AllowedGroupIDs[0] != "g1" {
					t.Fatalf("lost subscription constraint: %+v", call)
				}
			}
			if tc.want == "" {
				var api *serving.APIError
				if !errors.As(err, &api) || api.Status != 404 || api.Code != "model_not_found" || len(got) != 0 {
					t.Fatalf("routes=%d err=%v", len(got), err)
				}
				return
			}
			if err != nil || len(got) != 1 || got[0].ModelCode != tc.want || got[0].EffectiveUpstreamModel() != "mapped-"+tc.want {
				t.Fatalf("got=%v err=%v", got, err)
			}
		})
	}
}

func TestRouteUnavailableDoesNotDiscloseInternalDetails(t *testing.T) {
	for _, tc := range []struct {
		codes  []runtime.RejectionCode
		status int
	}{
		{nil, 503}, {[]runtime.RejectionCode{runtime.RejectionModelBindingMissing}, 404},
		{[]runtime.RejectionCode{runtime.RejectionCredentialUnavailable, runtime.RejectionModelBindingMissing}, 503},
		{[]runtime.RejectionCode{runtime.RejectionNoActiveTarget}, 503},
	} {
		r := &runtime.NoRouteError{}
		for _, code := range tc.codes {
			r.Rejections = append(r.Rejections, runtime.RejectedTarget{Code: code, Detail: "internal-only"})
		}
		w := httptest.NewRecorder()
		writePipelineErrorByProtocol(w, domain.ProtocolAnthropicMessages, routePlanningError(r))
		body := w.Body.String()
		if w.Code != tc.status || strings.Contains(body, "internal-only") || tc.status == 404 && (!strings.Contains(body, "model_not_found") || !strings.Contains(body, "not_found_error")) {
			t.Fatalf("codes=%v got %d %s", tc.codes, w.Code, body)
		}
	}
}

func TestMessagesSafeErrorCodes(t *testing.T) {
	for _, code := range []string{"unsupported_parameter", "invalid_function_parameters", "upstream_error", "internal_request_123"} {
		w := httptest.NewRecorder()
		WriteRuntimeErrorByProtocol(w, domain.ProtocolAnthropicMessages, 400, "generic", code)
		want := code == "unsupported_parameter" || code == "invalid_function_parameters"
		if strings.Contains(w.Body.String(), `"code":"`+code+`"`) != want {
			t.Fatalf("code %s body %s", code, w.Body.String())
		}
	}
}

func TestMessagesSuffixDoesNotAffectOtherEndpoints(t *testing.T) {
	for _, path := range []string{"/v1/chat/completions", "/v1/messages/count_tokens"} {
		planner := &messagesPlanner{}
		req := &serving.Request{Subject: &identity.Subject{TenantID: "t"}, RequestedModel: "example[1m]", ClientProtocol: domain.ProtocolAnthropicMessages, ClientPath: path, CapabilityType: domain.CapabilityChat}
		if path == "/v1/chat/completions" {
			req.ClientProtocol = domain.ProtocolOpenAIChat
		}
		_, err := NewRuntimeRouteSelector(planner, nil).SelectCandidates(context.Background(), req)
		if err == nil || len(planner.calls) != 1 {
			t.Fatalf("path=%s calls=%d err=%v", path, len(planner.calls), err)
		}
	}
}
