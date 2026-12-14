package transport

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
	"xiaodou/dai/libs/go/httpx"
)

type AssistantPageParams struct {
	Cursor string `query:"cursor" maxLength:"2048"`
	Limit  int    `query:"limit" default:"20" minimum:"1" maximum:"100"`
}
type assistantListInput struct {
	AssistantPageParams
	IncludeArchived bool `query:"include_archived"`
}

type AssistantIDParams struct {
	AssistantID string `path:"assistantID" format:"uuid"`
}
type AssistantMutationHeaders struct {
	IdempotencyKey string `header:"Idempotency-Key" required:"true" minLength:"1" maxLength:"128"`
}
type AssistantRevisionHeader struct {
	ExpectedRevision int64 `header:"X-Expected-Revision" required:"true" minimum:"1"`
}
type assistantCreateInput struct {
	AssistantMutationHeaders
	Body ports.AssistantDefinition
}
type assistantUpdateInput struct {
	AssistantIDParams
	AssistantMutationHeaders
	AssistantRevisionHeader
	Body ports.AssistantDefinition
}
type assistantPublishInput struct {
	AssistantIDParams
	AssistantMutationHeaders
	AssistantRevisionHeader
	Body ports.PublishAssistant
}
type assistantCopyInput struct {
	AssistantIDParams
	AssistantMutationHeaders
}
type assistantStateInput struct {
	AssistantIDParams
	AssistantMutationHeaders
	AssistantRevisionHeader
	Body struct {
		State domain.State `json:"state" enum:"active,disabled,archived"`
	}
}
type assistantPreviewInput struct {
	AssistantIDParams
	Body struct {
		Values map[string]string `json:"values"`
	}
}
type assistantVersionsInput struct {
	AssistantIDParams
	AssistantPageParams
}
type assistantSummaryOutput struct{ Body ports.AssistantSummary }
type assistantDraftOutput struct{ Body ports.AssistantDraft }
type assistantListOutput struct {
	Body ports.Page[ports.AssistantSummary]
}
type assistantVersionsOutput struct {
	Body ports.Page[ports.AssistantVersionView]
}
type assistantPreviewOutput struct{ Body ports.AssistantPreview }

func registerAssistantRoutes(api huma.API, queries ports.AssistantQueries, commands ports.AssistantCommands, prefix, role string) {
	base := prefix + "/assistants"
	op := func(name, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: "ai-" + role + "-assistants-" + name, Method: method, Path: path, Summary: summary, Tags: []string{"workspace-assistants"}, MaxBodyBytes: 256 * 1024, Errors: []int{400, 401, 403, 404, 409, 503}}
	}
	readActor := func(ctx context.Context) (domain.Actor, error) {
		a, err := workspaceActorFromContext(ctx)
		if err != nil {
			return a, err
		}
		if queries == nil {
			return a, httpx.ErrUnavailable
		}
		return a, nil
	}
	writeActor := func(ctx context.Context) (domain.Actor, error) {
		a, err := workspaceActorFromContext(ctx)
		if err != nil {
			return a, err
		}
		if commands == nil {
			return a, httpx.ErrUnavailable
		}
		return a, nil
	}
	huma.Register(api, op("list", http.MethodGet, base, "本人维护的助手"), func(ctx context.Context, in *assistantListInput) (*assistantListOutput, error) {
		a, err := readActor(ctx)
		if err != nil {
			return nil, err
		}
		out, err := queries.List(ctx, a, ports.AssistantListQuery{PageRequest: ports.PageRequest{Cursor: in.Cursor, Limit: in.Limit}, IncludeArchived: in.IncludeArchived})
		if err != nil {
			return nil, mapServiceError(err)
		}
		return &assistantListOutput{Body: out}, nil
	})
	huma.Register(api, op("get", http.MethodGet, base+"/{assistantID}", "助手管理详情"), func(ctx context.Context, in *AssistantIDParams) (*assistantSummaryOutput, error) {
		a, err := readActor(ctx)
		if err != nil {
			return nil, err
		}
		out, err := queries.Get(ctx, a, in.AssistantID)
		if err != nil {
			return nil, mapServiceError(err)
		}
		return &assistantSummaryOutput{Body: out}, nil
	})
	createOp := op("create", http.MethodPost, base, "创建助手草稿")
	createOp.DefaultStatus = http.StatusCreated
	huma.Register(api, createOp, func(ctx context.Context, in *assistantCreateInput) (*assistantDraftOutput, error) {
		a, err := writeActor(ctx)
		if err != nil {
			return nil, err
		}
		out, err := commands.Create(ctx, a, in.Body, ports.Mutation{IdempotencyKey: in.IdempotencyKey})
		if err != nil {
			return nil, mapServiceError(err)
		}
		return &assistantDraftOutput{Body: out}, nil
	})
	huma.Register(api, op("draft", http.MethodGet, base+"/{assistantID}/draft", "读取助手草稿"), func(ctx context.Context, in *AssistantIDParams) (*assistantDraftOutput, error) {
		a, err := readActor(ctx)
		if err != nil {
			return nil, err
		}
		out, err := queries.GetDraft(ctx, a, in.AssistantID)
		if err != nil {
			return nil, mapServiceError(err)
		}
		return &assistantDraftOutput{Body: out}, nil
	})
	huma.Register(api, op("update-draft", http.MethodPatch, base+"/{assistantID}/draft", "编辑助手草稿"), func(ctx context.Context, in *assistantUpdateInput) (*assistantDraftOutput, error) {
		a, err := writeActor(ctx)
		if err != nil {
			return nil, err
		}
		out, err := commands.UpdateDraft(ctx, a, in.AssistantID, in.Body, ports.Mutation{IdempotencyKey: in.IdempotencyKey, ExpectedRevision: in.ExpectedRevision})
		if err != nil {
			return nil, mapServiceError(err)
		}
		return &assistantDraftOutput{Body: out}, nil
	})
	saveAction := "publish"
	if role == "user" {
		saveAction = "save"
	}
	huma.Register(api, op("publish", http.MethodPost, base+"/{assistantID}/"+saveAction, "保存助手有效版本"), func(ctx context.Context, in *assistantPublishInput) (*assistantSummaryOutput, error) {
		a, err := writeActor(ctx)
		if err != nil {
			return nil, err
		}
		out, err := commands.SaveVersion(ctx, a, in.AssistantID, in.Body, ports.Mutation{IdempotencyKey: in.IdempotencyKey, ExpectedRevision: in.ExpectedRevision})
		if err != nil {
			return nil, mapServiceError(err)
		}
		return &assistantSummaryOutput{Body: out}, nil
	})
	huma.Register(api, op("copy", http.MethodPost, base+"/{assistantID}/copies", "复制已保存的助手版本"), func(ctx context.Context, in *assistantCopyInput) (*assistantDraftOutput, error) {
		a, err := writeActor(ctx)
		if err != nil {
			return nil, err
		}
		out, err := commands.Copy(ctx, a, in.AssistantID, ports.Mutation{IdempotencyKey: in.IdempotencyKey})
		if err != nil {
			return nil, mapServiceError(err)
		}
		return &assistantDraftOutput{Body: out}, nil
	})
	huma.Register(api, op("state", http.MethodPut, base+"/{assistantID}/state", "停用、恢复或归档助手"), func(ctx context.Context, in *assistantStateInput) (*assistantSummaryOutput, error) {
		a, err := writeActor(ctx)
		if err != nil {
			return nil, err
		}
		out, err := commands.SetState(ctx, a, in.AssistantID, in.Body.State, ports.Mutation{IdempotencyKey: in.IdempotencyKey, ExpectedRevision: in.ExpectedRevision})
		if err != nil {
			return nil, mapServiceError(err)
		}
		return &assistantSummaryOutput{Body: out}, nil
	})
	huma.Register(api, op("preview", http.MethodPost, base+"/{assistantID}/preview", "预览配置，不调用模型"), func(ctx context.Context, in *assistantPreviewInput) (*assistantPreviewOutput, error) {
		a, err := writeActor(ctx)
		if err != nil {
			return nil, err
		}
		out, err := commands.Preview(ctx, a, in.AssistantID, in.Body.Values)
		if err != nil {
			return nil, mapServiceError(err)
		}
		return &assistantPreviewOutput{Body: out}, nil
	})
	huma.Register(api, op("versions", http.MethodGet, base+"/{assistantID}/versions", "助手版本记录"), func(ctx context.Context, in *assistantVersionsInput) (*assistantVersionsOutput, error) {
		a, err := readActor(ctx)
		if err != nil {
			return nil, err
		}
		out, err := queries.Versions(ctx, a, in.AssistantID, ports.PageRequest{Cursor: in.Cursor, Limit: in.Limit})
		if err != nil {
			return nil, mapServiceError(err)
		}
		return &assistantVersionsOutput{Body: out}, nil
	})
}
