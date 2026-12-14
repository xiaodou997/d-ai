package transport

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
	"xiaodou/dai/libs/go/httpx"
)

type assistantDistributionInput struct {
	AssistantIDParams
	AssistantMutationHeaders
	AssistantRevisionHeader
	Body ports.DistributionInput
}
type assistantRevokeInput struct {
	AssistantIDParams
	AssistantMutationHeaders
	AssistantRevisionHeader
	VersionID string `path:"versionID" format:"uuid"`
}
type OfficialRevisionHeader struct {
	ExpectedRevision int64 `header:"X-Expected-Revision" required:"true" minimum:"0" doc:"首次设置传 0，之后传当前租户设置 revision"`
}
type assistantOfficialSettingsInput struct {
	AssistantIDParams
	AssistantMutationHeaders
	OfficialRevisionHeader
	Body ports.OfficialSettingsInput
}
type AssistantSubmissionIDParams struct {
	SubmissionID string `path:"submissionID" format:"uuid"`
}
type assistantSubmitInput struct {
	AssistantIDParams
	AssistantMutationHeaders
	AssistantRevisionHeader
}
type assistantSubmissionListInput struct {
	AssistantPageParams
	State ports.SubmissionState `query:"state" enum:"pending,approved,rejected,withdrawn"`
}
type assistantWithdrawInput struct {
	AssistantSubmissionIDParams
	AssistantMutationHeaders
	AssistantRevisionHeader
}
type assistantReviewInput struct {
	AssistantSubmissionIDParams
	AssistantMutationHeaders
	AssistantRevisionHeader
	Body ports.ReviewInput
}
type assistantDistributionOutput struct{ Body ports.AssistantDistribution }
type assistantOfficialOutput struct{ Body ports.OfficialAssistant }
type assistantOfficialListOutput struct {
	Body ports.Page[ports.OfficialAssistant]
}
type assistantCatalogOutput struct {
	Body ports.Page[ports.CatalogAssistant]
}
type assistantSubmissionOutput struct{ Body ports.SubmissionView }
type assistantSubmissionListOutput struct {
	Body ports.Page[ports.SubmissionView]
}

func registerAssistantSharingRoutes(api huma.API, sharing ports.AssistantSharing, prefix, role string) {
	op := func(name, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: "ai-" + role + "-assistant-sharing-" + name, Method: method, Path: prefix + path, Summary: summary, Tags: []string{"workspace-assistants"}, MaxBodyBytes: 256 * 1024, Errors: []int{400, 401, 403, 404, 409, 503}}
	}
	actor := func(ctx context.Context) (domain.Actor, error) {
		a, err := workspaceActorFromContext(ctx)
		if err != nil {
			return a, err
		}
		if sharing == nil {
			return a, httpx.ErrUnavailable
		}
		return a, nil
	}
	if role == "admin" {
		huma.Register(api, op("distribution", http.MethodGet, "/assistants/{assistantID}/distribution", "官方助手授权范围"), func(ctx context.Context, in *AssistantIDParams) (*assistantDistributionOutput, error) {
			a, err := actor(ctx)
			if err != nil {
				return nil, err
			}
			out, err := sharing.Distribution(ctx, a, in.AssistantID)
			if err != nil {
				return nil, mapServiceError(err)
			}
			return &assistantDistributionOutput{Body: out}, nil
		})
		huma.Register(api, op("set-distribution", http.MethodPut, "/assistants/{assistantID}/distribution", "替换官方助手授权范围"), func(ctx context.Context, in *assistantDistributionInput) (*assistantDistributionOutput, error) {
			a, err := actor(ctx)
			if err != nil {
				return nil, err
			}
			out, err := sharing.SetDistribution(ctx, a, in.AssistantID, in.Body, ports.Mutation{IdempotencyKey: in.IdempotencyKey, ExpectedRevision: in.ExpectedRevision})
			if err != nil {
				return nil, mapServiceError(err)
			}
			return &assistantDistributionOutput{Body: out}, nil
		})
		huma.Register(api, op("revoke-version", http.MethodPost, "/assistants/{assistantID}/versions/{versionID}/revoke", "撤回官方助手版本"), func(ctx context.Context, in *assistantRevokeInput) (*assistantDistributionOutput, error) {
			a, err := actor(ctx)
			if err != nil {
				return nil, err
			}
			out, err := sharing.RevokeVersion(ctx, a, in.AssistantID, in.VersionID, ports.Mutation{IdempotencyKey: in.IdempotencyKey, ExpectedRevision: in.ExpectedRevision})
			if err != nil {
				return nil, mapServiceError(err)
			}
			return &assistantDistributionOutput{Body: out}, nil
		})
		return
	}
	huma.Register(api, op("catalog", http.MethodGet, "/assistant-catalog", "当前可使用的助手及输入表单"), func(ctx context.Context, in *AssistantPageParams) (*assistantCatalogOutput, error) {
		a, err := actor(ctx)
		if err != nil {
			return nil, err
		}
		out, err := sharing.Catalog(ctx, a, ports.PageRequest{Cursor: in.Cursor, Limit: in.Limit})
		if err != nil {
			return nil, mapServiceError(err)
		}
		return &assistantCatalogOutput{Body: out}, nil
	})
	huma.Register(api, op("submissions", http.MethodGet, "/assistant-submissions", "当前身份可查看的模板提交记录"), func(ctx context.Context, in *assistantSubmissionListInput) (*assistantSubmissionListOutput, error) {
		a, err := actor(ctx)
		if err != nil {
			return nil, err
		}
		out, err := sharing.Submissions(ctx, a, ports.SubmissionQuery{PageRequest: ports.PageRequest{Cursor: in.Cursor, Limit: in.Limit}, State: in.State})
		if err != nil {
			return nil, mapServiceError(err)
		}
		return &assistantSubmissionListOutput{Body: out}, nil
	})
	huma.Register(api, op("submission", http.MethodGet, "/assistant-submissions/{submissionID}", "已提交的模板快照"), func(ctx context.Context, in *AssistantSubmissionIDParams) (*assistantSubmissionOutput, error) {
		a, err := actor(ctx)
		if err != nil {
			return nil, err
		}
		out, err := sharing.Submission(ctx, a, in.SubmissionID)
		if err != nil {
			return nil, mapServiceError(err)
		}
		return &assistantSubmissionOutput{Body: out}, nil
	})
	if role == "user" {
		huma.Register(api, op("submit", http.MethodPost, "/assistants/{assistantID}/submissions", "提交当前模板快照给所属租户审核"), func(ctx context.Context, in *assistantSubmitInput) (*assistantSubmissionOutput, error) {
			a, err := actor(ctx)
			if err != nil {
				return nil, err
			}
			out, err := sharing.Submit(ctx, a, in.AssistantID, ports.Mutation{IdempotencyKey: in.IdempotencyKey, ExpectedRevision: in.ExpectedRevision})
			if err != nil {
				return nil, mapServiceError(err)
			}
			return &assistantSubmissionOutput{Body: out}, nil
		})
		huma.Register(api, op("withdraw", http.MethodPost, "/assistant-submissions/{submissionID}/withdraw", "撤回待审核模板"), func(ctx context.Context, in *assistantWithdrawInput) (*assistantSubmissionOutput, error) {
			a, err := actor(ctx)
			if err != nil {
				return nil, err
			}
			out, err := sharing.Withdraw(ctx, a, in.SubmissionID, ports.Mutation{IdempotencyKey: in.IdempotencyKey, ExpectedRevision: in.ExpectedRevision})
			if err != nil {
				return nil, mapServiceError(err)
			}
			return &assistantSubmissionOutput{Body: out}, nil
		})
		return
	}
	huma.Register(api, op("official-list", http.MethodGet, "/official-assistants", "获授权的官方助手及租户版本设置"), func(ctx context.Context, in *AssistantPageParams) (*assistantOfficialListOutput, error) {
		a, err := actor(ctx)
		if err != nil {
			return nil, err
		}
		out, err := sharing.OfficialAssistants(ctx, a, ports.PageRequest{Cursor: in.Cursor, Limit: in.Limit})
		if err != nil {
			return nil, mapServiceError(err)
		}
		return &assistantOfficialListOutput{Body: out}, nil
	})
	huma.Register(api, op("official-settings", http.MethodPut, "/official-assistants/{assistantID}/settings", "启停官方助手或接受指定版本"), func(ctx context.Context, in *assistantOfficialSettingsInput) (*assistantOfficialOutput, error) {
		a, err := actor(ctx)
		if err != nil {
			return nil, err
		}
		out, err := sharing.SetOfficialSettings(ctx, a, in.AssistantID, in.Body, ports.Mutation{IdempotencyKey: in.IdempotencyKey, ExpectedRevision: in.ExpectedRevision})
		if err != nil {
			return nil, mapServiceError(err)
		}
		return &assistantOfficialOutput{Body: out}, nil
	})
	for _, decision := range []struct {
		action, summary string
		approve         bool
	}{{"approve", "批准快照并发布独立租户助手", true}, {"reject", "拒绝模板并记录原因", false}} {
		huma.Register(api, op(decision.action, http.MethodPost, "/assistant-submissions/{submissionID}/"+decision.action, decision.summary), func(ctx context.Context, in *assistantReviewInput) (*assistantSubmissionOutput, error) {
			a, err := actor(ctx)
			if err != nil {
				return nil, err
			}
			out, err := sharing.Review(ctx, a, in.SubmissionID, decision.approve, in.Body, ports.Mutation{IdempotencyKey: in.IdempotencyKey, ExpectedRevision: in.ExpectedRevision})
			if err != nil {
				return nil, mapServiceError(err)
			}
			return &assistantSubmissionOutput{Body: out}, nil
		})
	}
}
