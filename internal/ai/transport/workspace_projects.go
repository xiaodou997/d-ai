package transport

import (
	"context"
	"mime"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
	"xiaodou/dai/libs/go/httpx"
)

type ProjectIDParams struct {
	ProjectID string `path:"projectID" format:"uuid"`
}
type projectListInput struct {
	AssistantPageParams
	State string `query:"state" default:"active" enum:"active,archived"`
}
type projectCreateInput struct {
	AssistantMutationHeaders
	Body ports.CreateProject
}
type projectRenameInput struct {
	ProjectIDParams
	AssistantMutationHeaders
	AssistantRevisionHeader
	Body ports.CreateProject
}
type projectStateInput struct {
	ProjectIDParams
	AssistantMutationHeaders
	AssistantRevisionHeader
	Body struct {
		State string `json:"state" enum:"active,archived,deleted"`
	}
}
type projectItemsInput struct {
	ProjectIDParams
	AssistantPageParams
}
type projectLinkInput struct {
	ProjectIDParams
	AssistantMutationHeaders
	AssistantRevisionHeader
	Body ports.ProjectReference
}
type artifactShareInput struct {
	AssistantMutationHeaders
	Body ports.ShareArtifact
}
type artifactSharePreviewInput struct{ Body ports.ShareArtifact }
type ArtifactGrantIDParams struct {
	GrantID string `path:"grantID" format:"uuid"`
}
type grantRevokeInput struct {
	ArtifactGrantIDParams
	AssistantMutationHeaders
	AssistantRevisionHeader
}
type sharedContentInput struct {
	ArtifactGrantIDParams
	AssetReadInput
}
type contentRestoreInput struct {
	AssistantMutationHeaders
	Kind             string `path:"kind" enum:"project,artifact,file"`
	ID               string `path:"id" format:"uuid"`
	ExpectedRevision int64  `header:"X-Expected-Revision" minimum:"0" doc:"Required positive revision for project restore; omit for immutable artifacts/files"`
}
type requestOriginInput struct {
	RequestID string `path:"requestID" maxLength:"128"`
}
type contentRestored struct {
	Restored bool `json:"restored"`
}
type projectOutput[T any] struct{ Body T }

func projectHandler[I, O any](library ports.ProjectLibrary, fn func(context.Context, domain.Actor, *I) (O, error)) func(context.Context, *I) (*projectOutput[O], error) {
	return func(ctx context.Context, in *I) (*projectOutput[O], error) {
		a, e := workspaceActorFromContext(ctx)
		if e != nil {
			return nil, e
		}
		if library == nil {
			return nil, httpx.ErrUnavailable
		}
		v, e := fn(ctx, a, in)
		if e != nil {
			return nil, mapServiceError(e)
		}
		return &projectOutput[O]{Body: v}, nil
	}
}
func registerProjectRoutes(api huma.API, library ports.ProjectLibrary) {
	op := func(name, method, path string) huma.Operation {
		return huma.Operation{OperationID: "ai-user-workspace-projects-" + name, Method: method, Path: "/api/v1/users/me/workspace" + path, Tags: []string{"workspace-projects"}, Errors: []int{400, 401, 403, 404, 409, 503}}
	}
	huma.Register(api, op("list", http.MethodGet, "/projects"), projectHandler(library, func(ctx context.Context, a domain.Actor, in *projectListInput) (ports.Page[ports.ProjectSummary], error) {
		return library.Projects(ctx, a, in.State, ports.PageRequest{Cursor: in.Cursor, Limit: in.Limit})
	}))
	huma.Register(api, op("get", http.MethodGet, "/projects/{projectID}"), projectHandler(library, func(ctx context.Context, a domain.Actor, in *ProjectIDParams) (ports.ProjectSummary, error) {
		return library.Project(ctx, a, in.ProjectID)
	}))
	huma.Register(api, op("create", http.MethodPost, "/projects"), projectHandler(library, func(ctx context.Context, a domain.Actor, in *projectCreateInput) (ports.ProjectSummary, error) {
		return library.CreateProject(ctx, a, in.Body, ports.Mutation{IdempotencyKey: in.IdempotencyKey})
	}))
	huma.Register(api, op("rename", http.MethodPatch, "/projects/{projectID}"), projectHandler(library, func(ctx context.Context, a domain.Actor, in *projectRenameInput) (ports.ProjectSummary, error) {
		return library.RenameProject(ctx, a, in.ProjectID, in.Body, ports.Mutation{IdempotencyKey: in.IdempotencyKey, ExpectedRevision: in.ExpectedRevision})
	}))
	huma.Register(api, op("state", http.MethodPut, "/projects/{projectID}/state"), projectHandler(library, func(ctx context.Context, a domain.Actor, in *projectStateInput) (ports.ProjectSummary, error) {
		return library.SetProjectState(ctx, a, in.ProjectID, in.Body.State, ports.Mutation{IdempotencyKey: in.IdempotencyKey, ExpectedRevision: in.ExpectedRevision})
	}))
	huma.Register(api, op("items", http.MethodGet, "/projects/{projectID}/items"), projectHandler(library, func(ctx context.Context, a domain.Actor, in *projectItemsInput) (ports.Page[ports.ProjectItem], error) {
		return library.ProjectItems(ctx, a, in.ProjectID, ports.PageRequest{Cursor: in.Cursor, Limit: in.Limit})
	}))
	for _, remove := range []bool{false, true} {
		method, name := http.MethodPost, "link"
		if remove {
			method, name = http.MethodDelete, "unlink"
		}
		huma.Register(api, op(name, method, "/projects/{projectID}/items"), projectHandler(library, func(ctx context.Context, a domain.Actor, in *projectLinkInput) (ports.ProjectSummary, error) {
			return library.LinkProject(ctx, a, in.ProjectID, in.Body, remove, ports.Mutation{IdempotencyKey: in.IdempotencyKey, ExpectedRevision: in.ExpectedRevision})
		}))
	}
	huma.Register(api, op("share-preview", http.MethodPost, "/artifact-grants/preview"), projectHandler(library, func(ctx context.Context, a domain.Actor, in *artifactSharePreviewInput) (ports.SharePreview, error) {
		return library.PreviewShare(ctx, a, in.Body)
	}))
	huma.Register(api, op("share", http.MethodPost, "/artifact-grants"), projectHandler(library, func(ctx context.Context, a domain.Actor, in *artifactShareInput) (ports.ArtifactGrantView, error) {
		return library.Share(ctx, a, in.Body, ports.Mutation{IdempotencyKey: in.IdempotencyKey})
	}))
	huma.Register(api, op("grants", http.MethodGet, "/artifact-grants"), projectHandler(library, func(ctx context.Context, a domain.Actor, in *AssistantPageParams) (ports.Page[ports.ArtifactGrantView], error) {
		return library.Grants(ctx, a, ports.PageRequest{Cursor: in.Cursor, Limit: in.Limit})
	}))
	huma.Register(api, op("revoke", http.MethodPost, "/artifact-grants/{grantID}/revoke"), projectHandler(library, func(ctx context.Context, a domain.Actor, in *grantRevokeInput) (ports.ArtifactGrantView, error) {
		return library.RevokeShare(ctx, a, in.GrantID, ports.Mutation{IdempotencyKey: in.IdempotencyKey, ExpectedRevision: in.ExpectedRevision})
	}))
	huma.Register(api, op("shared-list", http.MethodGet, "/shared-artifacts"), projectHandler(library, func(ctx context.Context, a domain.Actor, in *AssistantPageParams) (ports.Page[ports.SharedArtifact], error) {
		return library.Shared(ctx, a, ports.PageRequest{Cursor: in.Cursor, Limit: in.Limit})
	}))
	huma.Register(api, op("shared-get", http.MethodGet, "/shared-artifacts/{grantID}"), projectHandler(library, func(ctx context.Context, a domain.Actor, in *ArtifactGrantIDParams) (ports.SharedArtifact, error) {
		return library.SharedArtifact(ctx, a, in.GrantID)
	}))
	read := op("shared-content", http.MethodGet, "/shared-artifacts/{grantID}/files/{fileID}/content")
	read.Responses = map[string]*huma.Response{"200": {Description: "Currently authorized artifact bytes", Content: map[string]*huma.MediaType{"application/octet-stream": {Schema: &huma.Schema{Type: "string", Format: "binary"}}}}}
	huma.Register(api, read, func(ctx context.Context, in *sharedContentInput) (*assetContentOutput, error) {
		a, e := workspaceActorFromContext(ctx)
		if e != nil {
			return nil, e
		}
		if library == nil {
			return nil, httpx.ErrUnavailable
		}
		v, e := library.ReadShared(ctx, a, in.GrantID, in.FileID, in.Variant)
		if e != nil {
			return nil, mapServiceError(e)
		}
		disposition := "inline"
		if in.Download {
			disposition = "attachment"
		}
		return &assetContentOutput{ContentType: v.ContentType, CacheControl: "private, no-store", NoSniff: "nosniff", ContentDisposition: mime.FormatMediaType(disposition, map[string]string{"filename": v.Name}), Body: func(c huma.Context) { _, _ = c.BodyWriter().Write(v.Data) }}, nil
	})
	huma.Register(api, op("trash", http.MethodGet, "/trash"), projectHandler(library, func(ctx context.Context, a domain.Actor, in *AssistantPageParams) (ports.Page[ports.TrashItem], error) {
		return library.Trash(ctx, a, ports.PageRequest{Cursor: in.Cursor, Limit: in.Limit})
	}))
	huma.Register(api, op("restore", http.MethodPost, "/trash/{kind}/{id}/restore"), projectHandler(library, func(ctx context.Context, a domain.Actor, in *contentRestoreInput) (contentRestored, error) {
		e := library.Restore(ctx, a, in.Kind, in.ID, ports.Mutation{IdempotencyKey: in.IdempotencyKey, ExpectedRevision: in.ExpectedRevision})
		return contentRestored{Restored: e == nil}, e
	}))
	huma.Register(api, op("request-origin", http.MethodGet, "/requests/{requestID}/project"), projectHandler(library, func(ctx context.Context, a domain.Actor, in *requestOriginInput) (ports.RequestProjectOrigin, error) {
		return library.RequestOrigin(ctx, a, in.RequestID)
	}))
}
