package transport

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/danielgtaylor/huma/v2"
	"net/http"
	"strings"
	"time"
	"xiaodou/dai/internal/ai/domain"
)

type recordListInput struct {
	TimeBasis         string `query:"time_basis" enum:"requested_at,refunded_at" doc:"默认按原请求时间。平台和租户可在结算明细与汇总按退回时间查询，须提供起止时间，结束时间不包含在内"`
	RequestID         string `query:"request_id"`
	TenantName        string `query:"tenant_name"`
	UserName          string `query:"user_name"`
	Group             string `query:"group"`
	APIKeyName        string `query:"api_key_name"`
	ErrorCode         string `query:"error_code" maxLength:"100"`
	ErrorStage        string `query:"error_stage" maxLength:"100"`
	UpstreamAttempt   string `query:"upstream_attempt" enum:"attempted,not_attempted,unknown"`
	UpstreamAccountID string `query:"upstream_account_id" maxLength:"36"`
	SettlementFilter  string `query:"settlement_filter" enum:"review,charged_interrupted,refunded" doc:"管理端结算筛选。中断扣款仅包含当前已过账且实际扣款大于零的记录"`
	TenantID          string `query:"tenant_id"`
	UserID            string `query:"user_id"`
	Model             string `query:"model"`
	Source            string `query:"source"`
	From              string `query:"from"`
	To                string `query:"to"`
	Cursor            string `query:"cursor"`
	Limit             int    `query:"limit" default:"20" minimum:"1" maximum:"100"`
}
type usageOverviewInput struct {
	From     string `query:"from" required:"true" doc:"开始时间，RFC3339"`
	To       string `query:"to" required:"true" doc:"结束时间，不包含终点，时间跨度最多 93 天"`
	TimeZone string `query:"time_zone" default:"UTC" maxLength:"80" doc:"自然日分组使用的 IANA 时区"`
	Source   string `query:"source" maxLength:"80"`
}
type usageOverviewOutput struct{ Body domain.UsageOverview }

func usageOverviewQuery(ctx context.Context, in *usageOverviewInput) (domain.UsageOverviewQuery, error) {
	scope, err := recordScope(ctx, "", "")
	if err != nil {
		return domain.UsageOverviewQuery{}, err
	}
	if scope.Admin {
		return domain.UsageOverviewQuery{}, huma.Error403Forbidden("tenant or customer account required")
	}
	from, to, err := parseOptionalRFC3339Window(in.From, in.To)
	if err != nil {
		return domain.UsageOverviewQuery{}, err
	}
	if from == nil || to == nil || to.Sub(*from) > 93*24*time.Hour {
		return domain.UsageOverviewQuery{}, huma.Error400BadRequest("usage window must be between 0 and 93 days")
	}
	zone := strings.TrimSpace(in.TimeZone)
	if zone == "" {
		zone = "UTC"
	}
	if _, err := time.LoadLocation(zone); err != nil || zone == "Local" {
		return domain.UsageOverviewQuery{}, huma.Error400BadRequest("invalid time zone")
	}
	return domain.UsageOverviewQuery{RecordScope: scope, From: *from, To: *to, TimeZone: zone, Source: strings.TrimSpace(in.Source)}, nil
}

type recordListOutput struct{ Body domain.RecordPage }
type recordDetailInput struct {
	RequestID string `path:"requestID"`
}
type recordDetailOutput struct{ Body domain.RequestRecord }
type recordSummaryOutput struct{ Body domain.RecordSummary }
type recordRefundInput struct {
	RequestID string `path:"requestID"`
	Body      struct {
		Reason string `json:"reason" minLength:"1" maxLength:"500"`
	}
}
type recordRefundOutput struct {
	Body struct {
		Refunded bool `json:"refunded"`
	}
}

func recordScope(ctx context.Context, tenant, user string) (domain.RecordScope, error) {
	c := claimsFromContext(ctx)
	if c == nil {
		return domain.RecordScope{}, huma.Error401Unauthorized("authentication required")
	}
	switch c.UserType {
	case 1, 2:
		return domain.RecordScope{TenantID: tenant, UserID: user, Admin: true}, nil
	case 3:
		if c.TenantID == "" {
			return domain.RecordScope{}, huma.Error403Forbidden("tenant identity required")
		}
		return domain.RecordScope{TenantID: c.TenantID, UserID: user}, nil
	case 4:
		if c.TenantID == "" || c.UserID == "" {
			return domain.RecordScope{}, huma.Error403Forbidden("user identity required")
		}
		return domain.RecordScope{TenantID: c.TenantID, UserID: c.UserID, EndUser: true}, nil
	default:
		return domain.RecordScope{}, huma.Error403Forbidden("unsupported account type")
	}
}
func recordQuery(ctx context.Context, in *recordListInput, kind string) (domain.RecordQuery, error) {
	scope, err := recordScope(ctx, in.TenantID, in.UserID)
	if err != nil {
		return domain.RecordQuery{}, err
	}
	from, to, err := parseOptionalRFC3339Window(in.From, in.To)
	if err != nil {
		return domain.RecordQuery{}, err
	}
	q := domain.RecordQuery{RecordScope: scope, Kind: kind, RequestID: strings.TrimSpace(in.RequestID), TenantName: strings.TrimSpace(in.TenantName), UserName: strings.TrimSpace(in.UserName), Group: strings.TrimSpace(in.Group), APIKeyName: strings.TrimSpace(in.APIKeyName), Model: strings.TrimSpace(in.Model), Source: in.Source, From: from, To: to, Cursor: in.Cursor, Limit: in.Limit}
	if in.TimeBasis == "refunded_at" {
		if scope.EndUser {
			return domain.RecordQuery{}, huma.Error403Forbidden("operator access required for refund reconciliation")
		}
		if (kind != "settlements" && kind != "summary") || (in.SettlementFilter != "" && in.SettlementFilter != "refunded") || from == nil || to == nil || to.Sub(*from) > 93*24*time.Hour {
			return domain.RecordQuery{}, huma.Error400BadRequest("退回对账需查询结算记录，时间范围不能超过 93 天")
		}
		q.ByRefundTime = true
	}
	if in.ErrorCode != "" || in.ErrorStage != "" || in.UpstreamAttempt != "" || in.UpstreamAccountID != "" || in.SettlementFilter != "" {
		if !scope.Admin {
			return domain.RecordQuery{}, huma.Error403Forbidden("platform access required for diagnostic filters")
		}
		q.ErrorCode, q.ErrorStage = strings.TrimSpace(in.ErrorCode), strings.TrimSpace(in.ErrorStage)
		q.UpstreamAttempt, q.UpstreamAccountID = in.UpstreamAttempt, strings.TrimSpace(in.UpstreamAccountID)
		q.SettlementFilter = in.SettlementFilter
	}
	return q, nil
}
func registerRequestRecords(api huma.API, d UsageHTTPDeps) {
	registerRecordDebug(api, d)
	group := huma.NewGroup(api)
	group.UseMiddleware(userAuth(api, d.Auth, "", "authentication required"))
	for _, spec := range []struct{ path, kind, id string }{{"/api/v2/requests", "requests", "ai-v2-requests"}, {"/api/v2/request-errors", "errors", "ai-v2-request-errors"}, {"/api/v2/billing/settlements", "settlements", "ai-v2-settlements"}} {
		huma.Register(group, huma.Operation{OperationID: spec.id, Method: http.MethodGet, Path: spec.path, Summary: "请求与独立消费记录", Tags: []string{"request-records"}}, func(ctx context.Context, in *recordListInput) (*recordListOutput, error) {
			if d.Records == nil {
				return nil, huma.Error503ServiceUnavailable("request records unavailable")
			}
			q, err := recordQuery(ctx, in, spec.kind)
			if err != nil {
				return nil, err
			}
			page, err := d.Records.Records(ctx, q)
			if err != nil {
				if errors.Is(err, domain.ErrInvalidRecordCursor) {
					return nil, huma.Error400BadRequest("invalid record cursor")
				}
				return nil, huma.Error500InternalServerError("unable to read records")
			}
			return &recordListOutput{Body: page}, nil
		})
	}
	for _, path := range []string{"/api/v2/requests/{requestID}", "/api/v2/billing/settlements/{requestID}"} {
		id := "ai-v2-request-detail"
		if path != "/api/v2/requests/{requestID}" {
			id = "ai-v2-settlement-detail"
		}
		huma.Register(group, huma.Operation{OperationID: id, Method: http.MethodGet, Path: path, Summary: "请求与费用详情", Tags: []string{"request-records"}}, func(ctx context.Context, in *recordDetailInput) (*recordDetailOutput, error) {
			if d.Records == nil {
				return nil, huma.Error503ServiceUnavailable("request records unavailable")
			}
			scope, err := recordScope(ctx, "", "")
			if err != nil {
				return nil, err
			}
			record, err := d.Records.Record(ctx, scope, in.RequestID)
			if errors.Is(err, domain.ErrNotFound) {
				return nil, huma.Error404NotFound("record not found")
			}
			if err != nil {
				return nil, huma.Error500InternalServerError("unable to read record")
			}
			return &recordDetailOutput{Body: record}, nil
		})
	}
	huma.Register(group, huma.Operation{
		OperationID: "ai-v2-usage-overview", Method: http.MethodGet, Path: "/api/v2/usage-overview",
		Summary: "当前租户或用户的用量分布与净扣款", Tags: []string{"request-records"},
	}, func(ctx context.Context, in *usageOverviewInput) (*usageOverviewOutput, error) {
		q, err := usageOverviewQuery(ctx, in)
		if err != nil {
			return nil, err
		}
		if d.Records == nil {
			return nil, huma.Error503ServiceUnavailable("request records unavailable")
		}
		result, err := d.Records.UsageOverview(ctx, q)
		if err != nil {
			return nil, huma.Error500InternalServerError("unable to read usage overview")
		}
		return &usageOverviewOutput{Body: result}, nil
	})
	huma.Register(group, huma.Operation{OperationID: "ai-v2-record-summary", Method: http.MethodGet, Path: "/api/v2/request-summary", Summary: "用量与实际扣款日汇总", Tags: []string{"request-records"}}, func(ctx context.Context, in *recordListInput) (*recordSummaryOutput, error) {
		if d.Records == nil {
			return nil, huma.Error503ServiceUnavailable("request records unavailable")
		}
		q, err := recordQuery(ctx, in, "summary")
		if err != nil {
			return nil, err
		}
		r, err := d.Records.RecordSummary(ctx, q)
		if err != nil {
			return nil, huma.Error500InternalServerError("unable to read summary")
		}
		return &recordSummaryOutput{Body: r}, nil
	})
	admin := huma.NewGroup(api)
	admin.UseMiddleware(platformUserAuth(api, d.Auth))
	huma.Register(admin, huma.Operation{OperationID: "ai-v2-refund-settlement", Method: http.MethodPost, Path: "/api/v2/billing/settlements/{requestID}/refund", Summary: "全额退回实际费用与计费额度", Tags: []string{"request-records"}}, func(ctx context.Context, in *recordRefundInput) (*recordRefundOutput, error) {
		if d.Records == nil {
			return nil, huma.Error503ServiceUnavailable("settlements unavailable")
		}
		c := claimsFromContext(ctx)
		if c == nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		if err := d.Records.Refund(ctx, in.RequestID, in.Body.Reason, c.UserID); err != nil {
			return nil, huma.Error409Conflict("settlement cannot be refunded")
		}
		out := &recordRefundOutput{}
		out.Body.Refunded = true
		return out, nil
	})
}

type recordDebugInput struct{ Body domain.DebugSessionInput }
type recordDebugOutput struct{ Body domain.DebugSession }
type recordDebugPayloadOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         json.RawMessage
}
type recordDiagnosticInput struct {
	RequestID string `path:"requestID" maxLength:"128"`
	GrantID   string `query:"grant_id" format:"uuid"`
}

func registerRecordDebug(api huma.API, d UsageHTTPDeps) {
	group := huma.NewGroup(api)
	group.UseMiddleware(platformUserAuth(api, d.Auth))
	huma.Register(group, huma.Operation{OperationID: "ai-v2-debug-session", Method: http.MethodPost, Path: "/api/v2/request-debug-sessions", Summary: "旧调试会话已停用，请由内容所有者授权", Tags: []string{"request-records"}}, func(ctx context.Context, in *recordDebugInput) (*recordDebugOutput, error) {
		return nil, huma.NewError(http.StatusGone, "按租户、Key 或模型采集已停用；请由内容所有者授权指定管理员和具体对象")
	})
	debugRead := huma.NewGroup(api)
	debugRead.UseMiddleware(platformUserAuth(api, d.Auth))
	debugRead.UseMiddleware(requireRecentAuth(api, d.Auth.RecentAuth))
	huma.Register(debugRead, huma.Operation{OperationID: "ai-v2-debug-payload", Method: http.MethodGet, Path: "/api/v2/requests/{requestID}/debug", Summary: "读取所有者授权期间采集的调试内容", Tags: []string{"request-records"}}, func(ctx context.Context, in *recordDiagnosticInput) (*recordDebugPayloadOutput, error) {
		if in.GrantID == "" {
			return nil, huma.Error403Forbidden("需要内容所有者签发的 grant_id；历史未授权内容不可读取")
		}
		actor, err := workspaceActorFromContext(ctx)
		if err != nil {
			return nil, err
		}
		if d.Diagnostics == nil {
			return nil, huma.Error503ServiceUnavailable("diagnostics unavailable")
		}
		body, err := d.Diagnostics.RequestPayload(ctx, actor, in.GrantID, in.RequestID)
		if err != nil {
			return nil, mapServiceError(err)
		}
		return &recordDebugPayloadOutput{CacheControl: "private, no-store", Body: body}, nil
	})
}
