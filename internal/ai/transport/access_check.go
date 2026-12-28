package transport

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"xiaodou/dai/internal/ai/accesscheck"
	"xiaodou/dai/internal/ai/domain"
)

type AccessChecker interface {
	Check(context.Context, accesscheck.Query) (accesscheck.UserAccessReport, error)
}

type UserAccessCheckInput struct {
	UserID  string `path:"userID" maxLength:"128"`
	Model   string `query:"model" maxLength:"256"`
	GroupID string `query:"group_id" maxLength:"64"`
	Kind    string `query:"kind" enum:"chat,image" default:"chat"`
}
type adminAccessCheckInput struct {
	UserAccessCheckInput
	TenantID string `path:"tenantID" maxLength:"128"`
}
type accessCheckOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         accesscheck.UserAccessReport
}

func checkUserAccess(ctx context.Context, reader AccessChecker, in UserAccessCheckInput, tenantID string) (*accessCheckOutput, error) {
	claims := claimsFromContext(ctx)
	if claims == nil {
		return nil, huma.Error401Unauthorized("请先登录")
	}
	if claims.UserType == 3 {
		tenantID = claims.TenantID
	} else if claims.UserType != 1 && claims.UserType != 2 {
		return nil, huma.Error403Forbidden("没有检查权限")
	}
	if tenantID == "" || in.UserID == "" {
		return nil, huma.Error400BadRequest("请选择租户和用户")
	}
	if reader == nil {
		return nil, huma.Error503ServiceUnavailable("暂时无法检查")
	}
	report, err := reader.Check(ctx, accesscheck.Query{TenantID: tenantID, UserID: in.UserID, Kind: in.Kind, Model: strings.TrimSpace(in.Model), GroupID: strings.TrimSpace(in.GroupID)})
	if errors.Is(err, domain.ErrNotFound) {
		return nil, huma.Error404NotFound("当前租户内未找到该用户")
	}
	if err != nil {
		return nil, huma.Error503ServiceUnavailable("暂时无法检查，请稍后重试")
	}
	return &accessCheckOutput{CacheControl: "private, no-store", Body: report}, nil
}

func registerAccessCheck(api huma.API, d UsageHTTPDeps) {
	huma.Register(api, huma.Operation{Method: http.MethodGet, OperationID: "ai-tenant-user-access-check",
		Path: "/api/v1/tenants/me/users/{userID}/access-check", Summary: "只读核对本租户用户的工作台开通情况", Tags: []string{"user-access"}, Middlewares: huma.Middlewares{tenantUserAuth(api, d.Auth)}},
		func(ctx context.Context, in *UserAccessCheckInput) (*accessCheckOutput, error) {
			return checkUserAccess(ctx, d.Access, *in, "")
		})
	huma.Register(api, huma.Operation{Method: http.MethodGet, OperationID: "ai-admin-user-access-check",
		Path: "/api/v1/admin/tenants/{tenantID}/users/{userID}/access-check", Summary: "只读核对指定租户用户的工作台开通情况", Tags: []string{"user-access"}, Middlewares: huma.Middlewares{platformUserAuth(api, d.Auth)}},
		func(ctx context.Context, in *adminAccessCheckInput) (*accessCheckOutput, error) {
			return checkUserAccess(ctx, d.Access, in.UserAccessCheckInput, in.TenantID)
		})
}
