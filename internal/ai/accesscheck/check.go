// Package accesscheck explains admission for a single tenant user. It has no
// executor, registration step, token refresher, or mutation port.
package accesscheck

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"xiaodou/dai/internal/ai/commercial"
	"xiaodou/dai/internal/ai/core/identity"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/serving"
	"xiaodou/dai/internal/ai/subscription"
)

type Query struct{ TenantID, UserID, GroupID, Model, Kind string }
type Account struct{ TenantStatus, UserStatus, CredentialState string }
type UserAccessGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type UserAccessItem struct {
	Key     string `json:"key"`
	State   string `json:"state" enum:"ok,action,unknown"`
	Message string `json:"message"`
}
type UserAccessReport struct {
	TenantID  string            `json:"tenant_id"`
	UserID    string            `json:"user_id"`
	CheckedAt time.Time         `json:"checked_at"`
	Groups    []UserAccessGroup `json:"groups"`
	Models    []string          `json:"models"`
	GroupID   string            `json:"group_id"`
	Model     string            `json:"model"`
	Kind      string            `json:"kind"`
	Checks    []UserAccessItem  `json:"checks"`
}

type Directory interface {
	Account(context.Context, string, string) (Account, error)
	BillingOpen(context.Context) (bool, error)
	Models(context.Context, []string, domain.CapabilityType) (map[string]map[string]domain.UpstreamProtocol, error)
}
type Service struct {
	Directory Directory
	Bans      interface {
		IsTenantBanned(context.Context, string) (bool, error)
		IsBanned(context.Context, string) (bool, error)
	}
	Groups interface {
		ResolveAccessibleGroups(context.Context, identity.Subject) ([]commercial.AccessibleGroup, error)
	}
	Balances serving.AccountBalanceResolver
	Plans    interface {
		PreviewGate(context.Context, string, string) (subscription.GateDecision, bool, error)
	}
	Selector serving.RouteCandidateSelector
	Pricing  serving.BillingSnapshotResolver
	Lines    interface {
		Inspect(context.Context, []*domain.RouteCandidate) (bool, error)
	}
}

func (r *UserAccessReport) add(key, state, message string) {
	r.Checks = append(r.Checks, UserAccessItem{key, state, message})
}
func (r *UserAccessReport) unknown(key string) {
	r.add(key, "unknown", "暂时查不到，请稍后重新检查。")
}
func (r *UserAccessReport) status(ctx context.Context, key, id, status string, check func(context.Context, string) (bool, error)) {
	if status != "active" {
		reason := map[string]string{"disabled": "已停用", "suspended": "已暂停", "locked": "已锁定", "inherited_disabled": "随租户停用", "deleting": "正在注销", "purging": "正在注销"}[status]
		if reason == "" {
			r.unknown(key)
			return
		}
		r.add(key, "action", reason+"，请先核对停用或限制原因。")
		return
	}
	blocked, err := check(ctx, id)
	if err != nil {
		r.unknown(key)
	} else if blocked {
		r.add(key, "action", "当前存在访问限制，请联系管理员核对。")
	} else {
		r.add(key, "ok", "已启用，未发现访问限制。")
	}
}

func (s *Service) Check(ctx context.Context, q Query) (UserAccessReport, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if q.UserID == "" || q.TenantID == "" {
		return UserAccessReport{}, domain.ErrNotFound
	}
	a, err := s.Directory.Account(ctx, q.TenantID, q.UserID)
	if err != nil {
		return UserAccessReport{}, err
	}
	r := UserAccessReport{UserID: q.UserID, TenantID: q.TenantID, Kind: q.Kind, Model: strings.TrimSpace(q.Model), GroupID: q.GroupID, CheckedAt: time.Now().UTC(), Groups: []UserAccessGroup{}, Models: []string{}}
	r.status(ctx, "tenant", q.TenantID, a.TenantStatus, s.Bans.IsTenantBanned)
	r.status(ctx, "account", q.UserID, a.UserStatus, s.Bans.IsBanned)
	switch a.CredentialState {
	case "pending_activation":
		r.add("activation", "action", "请客户先完成首次激活。激活凭证失效时请走账号恢复流程。")
	case "active":
		r.add("activation", "ok", "已完成激活。")
	default:
		r.unknown("activation")
	}
	if open, e := s.Directory.BillingOpen(ctx); e != nil {
		r.unknown("billing")
	} else if !open {
		r.add("billing", "action", "平台结算暂时停止接收新请求，请联系平台处理。")
	} else {
		r.add("billing", "ok", "平台结算正在接收新请求。")
	}

	subject := identity.Subject{TenantID: q.TenantID, UserID: q.UserID, Scope: identity.ScopeUser, AuthMethod: identity.AuthMethodJWT, RequestSource: identity.RequestSourceWebChat}
	req := &serving.Request{Subject: &subject, StartedAt: r.CheckedAt, CapabilityType: domain.CapabilityChat, IsStream: true}
	if q.Kind == "image" {
		req.CapabilityType = domain.CapabilityImage
		req.IsStream = false
		subject.RequestSource = identity.RequestSourceWebImage
	}
	groupErr, modelErr := s.options(ctx, &r, req)
	groupName := ""
	for _, g := range r.Groups {
		if g.ID == r.GroupID {
			groupName = g.Name
			break
		}
	}
	subject.GroupID = r.GroupID
	var plan subscription.GateDecision
	var pending bool
	var planErr error
	if q.Kind != "image" {
		plan, pending, planErr = s.Plans.PreviewGate(ctx, q.TenantID, q.UserID)
	}
	// Image jobs run asynchronously and do not use the subscription gate.
	payg := q.Kind == "image"
	uncertain := !payg && (pending || planErr != nil)
	_, included := plan.GroupQuotaDebitMultipliers[r.GroupID]
	covered := groupName != "" && !payg && !uncertain && plan.Covered && included
	req.BillingSource = subscription.BillingSourcePayg
	if covered {
		req.BillingSource = subscription.BillingSourceSubscription
		req.SubscriptionID = plan.SubscriptionID
		req.SubscriptionGroupQuotaDebitMultipliers = plan.GroupQuotaDebitMultipliers
	}
	balances, balanceErr := s.Balances.ResolveBalances(ctx, q.TenantID, q.UserID)
	r.funds(balances, balanceErr, plan, covered, uncertain, pending, payg, groupName == "")
	if groupErr || r.GroupID == "" {
		if groupErr {
			r.unknown("groups")
		} else {
			r.add("groups", "action", "没有已开放的分组，请检查默认开放和个人分组授权。")
		}
		return r, nil
	}
	if groupName == "" {
		r.add("groups", "action", "选定分组已停用或未对该用户开放，请核对分组权限。")
		return r, nil
	}
	r.add("groups", "ok", "可使用分组「"+groupName+"」。")
	if modelErr {
		r.unknown("model")
		return r, nil
	}
	if r.Model == "" {
		r.add("model", "action", "这个分组没有可选模型。可输入客户使用的模型名称进一步检查。")
		return r, nil
	}
	s.inspectModel(ctx, &r, req)
	return r, nil
}

func (r *UserAccessReport) funds(b serving.AccountBalances, balanceErr error, plan subscription.GateDecision, covered, uncertain, pending, payg, groupErr bool) {
	switch {
	case balanceErr != nil:
		r.unknown("tenant_balance")
	case b.TenantMicroUSD <= 0:
		r.add("tenant_balance", "action", "租户余额不足。请先核对租户资金，个人充值无法解除此限制。")
	default:
		r.add("tenant_balance", "ok", "租户有可用余额。")
	}
	switch {
	case payg:
		r.add("plan", "ok", "异步生图按余额计费，不占用订阅额度。")
	case pending:
		r.add("plan", "unknown", "有待生效套餐。检查不会激活套餐，实际使用时重新判定。")
	case uncertain || (groupErr && plan.Covered):
		r.unknown("plan")
	case covered:
		r.add("plan", "ok", "当前分组在套餐内，总额度和限额周期均有余量。")
	case plan.SubscriptionID == "":
		r.add("plan", "ok", "没有生效中的套餐，按余额计费。")
	case !plan.Covered:
		r.add("plan", "ok", "套餐总额度或周期额度已用完，转为按余额计费。")
	default:
		r.add("plan", "ok", "当前分组未被套餐覆盖，按余额计费。")
	}
	switch {
	case balanceErr != nil || !b.UserPresent:
		r.unknown("user_balance")
	case b.UserMicroUSD < 0:
		r.add("user_balance", "action", "账户有欠费，即使有套餐也需先结清。")
	case b.UserMicroUSD > 0:
		r.add("user_balance", "ok", "个人有可用余额。")
	case covered:
		r.add("user_balance", "ok", "个人余额为零，当前分组可用订阅额度。")
	case uncertain || groupErr || r.GroupID == "":
		r.add("user_balance", "unknown", "个人余额为零，需先确认分组和套餐能否覆盖。")
	default:
		r.add("user_balance", "action", "当前需按余额计费，个人余额为零。请核对充值或套餐覆盖。")
	}
}

func (s *Service) options(ctx context.Context, r *UserAccessReport, req *serving.Request) (bool, bool) {
	groups, err := s.Groups.ResolveAccessibleGroups(ctx, *req.Subject)
	if err != nil {
		return true, false
	}
	ids := make([]string, 0, len(groups))
	for _, g := range groups {
		ids = append(ids, g.Group.ID)
		r.Groups = append(r.Groups, UserAccessGroup{g.Group.ID, g.Group.Name})
	}
	if len(ids) == 0 {
		return false, false
	}
	models, err := s.Directory.Models(ctx, ids, req.CapabilityType)
	if r.GroupID == "" {
		r.GroupID = ids[0]
		for _, id := range ids {
			if r.Model != "" && models[id][r.Model] != "" || r.Model == "" && len(models[id]) > 0 {
				r.GroupID = id
				break
			}
		}
	}
	if err != nil {
		return false, true
	}
	for code := range models[r.GroupID] {
		r.Models = append(r.Models, code)
	}
	sort.Strings(r.Models)
	if r.Model == "" && len(r.Models) > 0 {
		r.Model = r.Models[0]
	}
	req.RequestedModel, req.ModelCode = r.Model, r.Model
	req.ClientProtocol = models[r.GroupID][r.Model]
	return false, false
}

func (s *Service) inspectModel(ctx context.Context, r *UserAccessReport, req *serving.Request) {
	listed := req.ClientProtocol != ""
	protocols := []domain.UpstreamProtocol{req.ClientProtocol}
	if !listed {
		// The visible catalog already requires prices. An operator can type a
		// missing model to diagnose its binding without contacting any provider.
		protocols = []domain.UpstreamProtocol{domain.ProtocolOpenAIResponses, domain.ProtocolOpenAIChat, domain.ProtocolAnthropicMessages, domain.ProtocolGeminiGenerate}
		if req.CapabilityType == domain.CapabilityImage {
			protocols = []domain.UpstreamProtocol{domain.ProtocolOpenAIImages}
		}
	}
	route := serving.RouteCandidatesStep{Selector: s.Selector}
	var err error
	for _, protocol := range protocols {
		req.ClientProtocol = protocol
		err = route.Execute(ctx, req)
		if err == nil {
			break
		}
		var failure *serving.APIError
		if !errors.As(err, &failure) || errors.Unwrap(failure) != nil || (failure.Code != "no_available_route" && failure.Code != "endpoint_not_allowed") {
			break
		}
	}
	if err != nil {
		var api *serving.APIError
		if !errors.As(err, &api) || errors.Unwrap(api) != nil {
			r.unknown("model")
			return
		}
		switch api.Code {
		case "no_accessible_group":
			r.add("model", "action", "分组权限已变化，请重新检查。")
		case "endpoint_not_allowed":
			r.add("model", "action", "当前分组未开放所需的接入方式，请核对分组设置。")
		case "no_available_route":
			reason := "当前分组没有可用的模型线路，请核对模型名称和分组绑定。"
			for _, skip := range req.PlanningSkipped {
				switch skip.SelectionReason {
				case "rejected:credential_unavailable", "rejected:target_inactive", "rejected:binding_unavailable":
					reason = "模型线路暂不可用，请联系平台检查服务账号。"
				case "rejected:protocol_incompatible":
					reason = "模型不支持当前接入方式，请检查分组的接入设置。"
				case "rejected:access_denied":
					reason = "该分组未获服务授权，请联系平台确认。"
				}
			}
			r.add("model", "action", reason)
		default:
			r.unknown("model")
		}
		return
	}
	if listed {
		r.add("model", "ok", "工作台可见，已匹配模型和接入方式。")
	} else {
		r.add("model", "action", "工作台没有列出此模型，请核对分组、模型名称与价格。")
	}
	if err := (&serving.BillingGuardStep{Resolver: s.Pricing}).Execute(ctx, req); err != nil {
		var api *serving.APIError
		if errors.As(err, &api) && api.Code == "no_price_configured" {
			r.add("price", "action", "缺少完整的销售或结算价格。请核对该分组绑定的价格表。")
		} else {
			r.unknown("price")
		}
		return
	}
	r.add("price", "ok", "存在同时配置销售价和结算价的线路。")
	ready, err := s.Lines.Inspect(ctx, req.Candidates)
	if err != nil {
		r.unknown("line")
	} else if !ready {
		r.add("line", "action", "当前线路受限、繁忙或没有可用服务账号，请稍后重查。")
	} else {
		r.add("line", "ok", "至少一条已定价线路当前未发现限制。")
	}
}
