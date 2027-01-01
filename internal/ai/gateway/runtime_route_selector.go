package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"go.uber.org/zap"

	"xiaodou/dai/internal/ai/commercial"
	coreidentity "xiaodou/dai/internal/ai/core/identity"
	coreruntime "xiaodou/dai/internal/ai/core/runtime"
	"xiaodou/dai/internal/ai/core/surface"
	coreupstream "xiaodou/dai/internal/ai/core/upstream"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/runtimecompat"
	"xiaodou/dai/internal/ai/serving"
	"xiaodou/dai/internal/ai/subscription"
)

type routePlanner interface {
	Resolve(context.Context, coreidentity.Subject, coreruntime.Request) (coreruntime.RoutePlan, error)
}

// RuntimeRouteSelector is the only adapter from commercial route planning to
// serving candidates. It runs after subscription gating inside the pipeline.
type RuntimeRouteSelector struct {
	planner routePlanner
	logger  *zap.Logger
}

func NewRuntimeRouteSelector(planner routePlanner, logger *zap.Logger) *RuntimeRouteSelector {
	if logger == nil {
		logger = zap.NewNop()
	}
	return &RuntimeRouteSelector{planner: planner, logger: logger}
}

func (s *RuntimeRouteSelector) SelectCandidates(ctx context.Context, req *serving.Request) ([]*domain.RouteCandidate, error) {
	if s == nil || s.planner == nil {
		return nil, errors.New("runtime route planner is not configured")
	}
	subject := req.RuntimeSubject()
	if subject == nil {
		return nil, errors.New("missing runtime subject")
	}
	capability := req.RuntimeCapability
	if capability == "" {
		capability = runtimecompat.CapabilityToCore(req.CapabilityType)
	}
	clientSurface, err := runtimecompat.ProtocolToSurfaceForCapability(req.ClientProtocol, capability)
	if err != nil {
		return nil, err
	}
	planReq := coreruntime.Request{
		RequestID:       req.RequestID,
		TraceID:         req.TraceID,
		Capability:      capability,
		ClientSurface:   clientSurface,
		RequestedModel:  req.RequestedModel,
		ResolvedModelID: req.ModelCode,
		Body:            requestBody(req),
		Stream:          req.IsStream,
		ReceivedAt:      req.StartedAt,
	}
	if req.BillingSource == subscription.BillingSourceSubscription {
		planReq.AllowedGroupIDs = mapKeys(req.SubscriptionGroupQuotaDebitMultipliers)
	}

	plan, err := s.planner.Resolve(ctx, *subject, planReq)
	if errors.Is(err, coreruntime.ErrNoAllowedGroup) {
		// The caller can access routes, but none belongs to the subscription plan.
		// Preserve the established contract by switching this request to PAYG and
		// resolving again without the subscription membership constraint.
		req.BillingSource = subscription.BillingSourcePayg
		req.SubscriptionID = ""
		req.SubscriptionGroupQuotaDebitMultipliers = nil
		planReq.AllowedGroupIDs = nil
		plan, err = s.planner.Resolve(ctx, *subject, planReq)
	}
	if err != nil && req.ClientProtocol == domain.ProtocolAnthropicMessages && req.CapabilityType == domain.CapabilityChat && req.ClientPath == "/v1/messages" {
		plan, err = s.resolveMessagesAlias(ctx, *subject, planReq, err)
	}
	if err != nil {
		var noRoute *coreruntime.NoRouteError
		if errors.As(err, &noRoute) {
			req.PlanningSkipped = planRejectedToRecords(noRoute.Rejections)
		}
		s.logRouteFailure(req, subject, err)
		return nil, routePlanningError(err)
	}

	candidates := make([]*domain.RouteCandidate, 0, len(plan.Candidates))
	seen := map[string]bool{}
	compactEndpoint := domain.IsResponsesCompactPath(req.ClientPath)
	nativeCompaction := compactEndpoint || (req.ClientProtocol == domain.ProtocolOpenAIResponses && hasCompactionInput(planReq.Body))
	for _, planned := range plan.Candidates {
		candidate, convertErr := plannedCandidate(planned, planReq)
		if convertErr != nil {
			return nil, convertErr
		}
		if nativeCompaction && candidate.Protocol != domain.ProtocolOpenAIResponses {
			continue
		}
		if compactEndpoint {
			candidate.Operation += ":compact"
		}
		if strings.HasSuffix(req.ClientPath, "/images/edits") {
			candidate.Operation += ":edit"
		}
		candidate.CandidateID = domain.CandidateIdentity(candidate.RouteID, candidate.EndpointID, candidate.ModelCode+"\x00"+candidate.EffectiveUpstreamModel(), candidate.Operation)
		if seen[candidate.Key()] {
			continue
		}
		seen[candidate.Key()] = true
		candidates = append(candidates, candidate)
	}
	// Persist planner verdicts (resolver rejected these targets before they
	// could become candidates / touch a slot). They surface in attempts_detail
	// as outcome=rejected + Skipped=true, giving operators the WHY without
	// polluting req.Attempts / the retry budget / X-Route-Trace.
	req.PlanningSkipped = planRejectedToRecords(plan.Rejections)
	if len(candidates) == 0 && nativeCompaction {
		return nil, &serving.APIError{Status: http.StatusServiceUnavailable, Code: "no_compaction_route", Message: "No native Responses route is available for compaction."}
	}
	return candidates, nil
}

// Codex V2 sends the trigger and later replays the encrypted state on /responses.
// Text, tool arguments and nested content can mention the same names.
func hasCompactionInput(body []byte) bool {
	if !bytes.Contains(body, []byte("compaction")) && !bytes.Contains(body, []byte(`\u`)) {
		return false
	}
	var request struct {
		Input []struct{ Type string } `json:"input"`
	}
	if json.Unmarshal(body, &request) != nil {
		return false
	}
	for _, item := range request.Input {
		if item.Type == "compaction_trigger" || domain.IsResponsesCompactionItem(item.Type) {
			return true
		}
	}
	return false
}

// planRejectedToRecords planner 阶段被拒绝的目标转为 serving AttemptRecord，
// 仅作为 admin-only attempts_detail 的观察轨迹写入 req.PlanningSkipped。
// 不写入 req.Attempts，因此不影响重试预算 / 429 退避 / X-Route-Trace。
func planRejectedToRecords(rejections []coreruntime.RejectedTarget) []serving.AttemptRecord {
	if len(rejections) == 0 {
		return nil
	}
	records := make([]serving.AttemptRecord, 0, len(rejections))
	for _, r := range rejections {
		records = append(records, serving.AttemptRecord{
			RouteID:         r.RouteID,
			GroupID:         r.Group.Group.ID,
			RoutePolicy:     string(r.Group.Group.RoutePolicy),
			GroupRank:       r.GroupRank,
			TargetPriority:  int(r.Target.Priority),
			SelectionReason: "rejected:" + string(r.Code),
			TargetID:        r.Target.TargetID,
			ProviderCode:    string(r.Target.TargetKind),
			EndpointID:      r.Target.TargetID,
			UpstreamModel:   r.ModelID,
			HTTPStatus:      0,
			Outcome:         serving.ResultRejected,
			ErrorMsg:        string(r.Code) + ": " + r.Detail,
			Score:           0,
		})
	}
	return records
}

func plannedCandidate(planned coreruntime.PlannedTarget, req coreruntime.Request) (*domain.RouteCandidate, error) {
	binding := planned.Binding
	modelBinding := binding.ModelBinding
	up := binding.Upstream
	providerProtocol, err := runtimecompat.SurfaceToProtocolForCapability(modelBinding.RequestSurface, req.Capability)
	if err != nil {
		return nil, err
	}
	upstreamModel := modelBinding.UpstreamModelName
	if upstreamModel == "" {
		upstreamModel = planned.ModelID
	}
	group := planned.Group.Group
	cand := &domain.RouteCandidate{
		RouteID:                      planned.RouteID,
		CandidateID:                  domain.CandidateIdentity(planned.RouteID, binding.EndpointID, upstreamModel, string(req.ClientSurface)),
		Operation:                    string(modelBinding.RequestSurface),
		GroupRank:                    planned.GroupRank,
		TargetPriority:               planned.TargetPriority,
		SupportsStream:               true,
		ModelCode:                    planned.ModelID,
		CapabilityType:               runtimecompat.CapabilityFromCore(req.Capability),
		RequestedModel:               firstNonEmptyRuntime(req.RequestedModel, planned.ModelID),
		ResolvedProviderFamily:       string(up.ProviderFamily),
		GroupAllowProtocolConversion: group.AllowProtocolConversion,
		RoutePolicy:                  string(group.RoutePolicy),
		Protocol:                     providerProtocol,
		BaseURL:                      up.BaseURL,
		RequestPath:                  binding.RequestPath,
		Timeouts:                     routeTimeoutsFromUpstream(runtimecompat.CapabilityFromCore(req.Capability), up),
		ProviderCode:                 firstNonEmptyRuntime(up.Code, up.Name, up.ID),
		UpstreamConcurrencyLimit:     up.ConcurrencyLimit,
		ImageStreamMode:              imagePolicyString(modelBinding.Config, "stream_mode", domain.ImageStreamModeForceSync),
		ImageEditTransport:           imagePolicyString(modelBinding.Config, "edit_transport", domain.ImageEditTransportMultipart),
		ImageUpstreamResponseFormat:  imagePolicyString(modelBinding.Config, "upstream_response_format", ""),
		ImageMaxOutputCount:          imagePolicyInt(modelBinding.Config, "max_output_count", domain.DefaultImageOutputCount),
		ImageEditMaxOutputCount:      imagePolicyInt(modelBinding.Config, "edit_max_output_count", domain.DefaultImageOutputCount),
		AccountPriceBookID:           binding.CostPriceBookID,
		TenantMultiplier:             normalizedTenantMultiplier(binding.TenantMultiplier),
		CostPer1kTokens:              binding.CostPer1kTokens,
		GroupID:                      group.ID,
		GroupName:                    group.Name,
		RetailPriceBookID:            group.RetailPriceBookID,
		GroupDefaultUserMultiplier:   group.DefaultUserMultiplier,
		ConversionBucket:             binding.ConversionBucket,
	}
	if planned.MatchedRule != nil {
		cand.MatchedDispatchRuleID = planned.MatchedRule.ID
		cand.MatchedDispatchRuleSummary = fmt.Sprintf("%s:%s -> %s", planned.MatchedRule.MatchType, planned.MatchedRule.MatchValue, planned.MatchedRule.TargetModelID)
	}
	switch modelBinding.UpstreamKind {
	case coreupstream.AccessModeDirect:
		cand.AccountID = up.ID
		cand.EndpointID = binding.EndpointID
		cand.UpstreamModel = upstreamModel
		cand.APIKeyCiphertext = binding.APIKeyCiphertext
		cand.EndpointAuthScheme = binding.EndpointAuthScheme
		cand.EndpointAuthHeader = binding.EndpointAuthHeader
		cand.ExtraHeaders = mapStringCopy(binding.ExtraHeaders)
	case coreupstream.AccessModeOAuthPool:
		cand.PoolID = up.ID
		cand.PoolUpstreamModel = upstreamModel
		cand.UpstreamModel = upstreamModel
		cand.FixedProviderType = domain.FixedProviderType(binding.FixedProviderType)
		cand.OAuthStrategy = string(binding.SelectionStrategy)
	default:
		return nil, errors.New("unsupported upstream binding mode")
	}
	return cand, nil
}

// logRouteFailure records why a request could not be routed.
//
// The client sees only a safe error category, never the internal groups,
// targets, and credentials named by the rejection details.
// That leaves the server as the only place the actual cause can live, and until
// this existed there was none: a mismatched secret master key silently
// dropped every candidate and produced no log line at all.
func (s *RuntimeRouteSelector) logRouteFailure(req *serving.Request, subject *coreidentity.Subject, err error) {
	fields := []zap.Field{
		zap.String("request_id", req.RequestID),
		zap.String("model", req.ModelCode),
		zap.String("tenant_id", subject.TenantID),
		zap.Error(err),
	}

	var noRoute *coreruntime.NoRouteError
	if !errors.As(err, &noRoute) {
		// Planning failed before any target was evaluated (no accessible group,
		// endpoint not enabled, ...). The error itself is the whole story.
		s.logger.Warn("route planning failed", fields...)
		return
	}
	for _, rejected := range noRoute.Rejections {
		fields = append(fields, zap.String("rejected."+rejected.Target.ID, string(rejected.Code)+": "+rejected.Detail))
	}
	s.logger.Warn("no executable route candidate", append(fields,
		zap.Int("rejected_targets", len(noRoute.Rejections)))...)
}

// Exact bindings win. On a pure miss, try the Messages context suffix once,
// through the same authorization, subscription and pricing model resolution.
// No provider request has been made, and the original request stays auditable.
func (s *RuntimeRouteSelector) resolveMessagesAlias(ctx context.Context, subject coreidentity.Subject, req coreruntime.Request, original error) (coreruntime.RoutePlan, error) {
	var denied *commercial.ModelNotAllowedError
	if !coreruntime.IsModelUnavailable(original) || (errors.As(original, &denied) && denied.MatchedRule) {
		return coreruntime.RoutePlan{}, original
	}
	name := strings.TrimSpace(req.RequestedModel)
	base := name
	for len(base) >= 4 && strings.EqualFold(base[len(base)-4:], "[1m]") {
		base = strings.TrimSpace(base[:len(base)-4])
	}
	if base == "" || base == name {
		return coreruntime.RoutePlan{}, original
	}
	req.RequestedModel, req.ResolvedModelID = base, base
	plan, err := s.planner.Resolve(ctx, subject, req)
	if errors.Is(err, coreruntime.ErrNoAllowedGroup) {
		return coreruntime.RoutePlan{}, original
	}
	if err != nil {
		return coreruntime.RoutePlan{}, err
	}
	var compatible []coreruntime.PlannedTarget
	for _, target := range plan.Candidates {
		wire := target.Binding.ModelBinding.RequestSurface
		if target.Group.Group.AllowProtocolConversion && (wire == surface.OpenAIChat || wire == surface.OpenAIResponses) {
			compatible = append(compatible, target)
		}
	}
	if len(compatible) == 0 {
		return coreruntime.RoutePlan{}, original
	}
	plan.Candidates = compatible
	return plan, nil
}

func routePlanningError(err error) error {
	switch {
	case errors.Is(err, commercial.ErrNoAccessibleGroup):
		return &serving.APIError{Status: http.StatusForbidden, Code: "no_accessible_group", Message: "no group is accessible to this caller"}
	case errors.Is(err, commercial.ErrClientSurfaceNotAllowed):
		return &serving.APIError{Status: http.StatusForbidden, Code: "endpoint_not_allowed", Message: "this API endpoint is not enabled for the accessible groups"}
	case coreruntime.IsModelUnavailable(err):
		return &serving.APIError{Status: http.StatusNotFound, Code: "model_not_found", Message: "Requested model is not available."}
	case errors.Is(err, coreruntime.ErrNoDispatchOption), errors.Is(err, coreruntime.ErrNoRouteCandidates):
		return &serving.APIError{Status: http.StatusServiceUnavailable, Code: "no_available_route", Message: "no available upstream route for this request"}
	default:
		return err
	}
}

func requestBody(req *serving.Request) []byte {
	if req == nil || req.Envelope == nil {
		return nil
	}
	return req.Envelope.ClientBody
}

func mapKeys(values map[string]float64) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return keys
}
