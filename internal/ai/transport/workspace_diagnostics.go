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

type DiagnosticGrantIDParams struct {
	GrantID string `path:"grantID" format:"uuid"`
}
type diagnosticCreateInput struct {
	AssistantMutationHeaders
	Body ports.DiagnosticConsent
}
type diagnosticRevokeInput struct {
	DiagnosticGrantIDParams
	AssistantMutationHeaders
	AssistantRevisionHeader
}
type diagnosticFileInput struct {
	DiagnosticGrantIDParams
	AssetReadInput
}
type diagnosticOutput[T any] struct {
	CacheControl string `header:"Cache-Control"`
	Body         T
}

func diagnosticHandler[I, O any](library ports.DiagnosticLibrary, fn func(context.Context, domain.Actor, *I) (O, error)) func(context.Context, *I) (*diagnosticOutput[O], error) {
	return func(ctx context.Context, in *I) (*diagnosticOutput[O], error) {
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
		return &diagnosticOutput[O]{CacheControl: "private, no-store", Body: v}, nil
	}
}
func registerDiagnosticRoutes(api huma.API, library ports.DiagnosticLibrary, prefix, role string, admin bool) {
	op := func(name, method, path string) huma.Operation {
		return huma.Operation{OperationID: "ai-" + role + "-workspace-diagnostics-" + name, Method: method, Path: prefix + path, Tags: []string{"workspace-diagnostics"}, Errors: []int{400, 401, 403, 404, 409, 503}}
	}
	huma.Register(api, op("list", http.MethodGet, "/diagnostic-grants"), diagnosticHandler(library, func(ctx context.Context, a domain.Actor, in *AssistantPageParams) (ports.Page[ports.DiagnosticGrantView], error) {
		return library.Grants(ctx, a, ports.PageRequest{Cursor: in.Cursor, Limit: in.Limit})
	}))
	huma.Register(api, op("events", http.MethodGet, "/content-access-events"), diagnosticHandler(library, func(ctx context.Context, a domain.Actor, in *AssistantPageParams) (ports.Page[ports.ContentAccessEvent], error) {
		return library.Events(ctx, a, ports.PageRequest{Cursor: in.Cursor, Limit: in.Limit})
	}))
	if admin {
		return
	}
	huma.Register(api, op("create", http.MethodPost, "/diagnostic-grants"), diagnosticHandler(library, func(ctx context.Context, a domain.Actor, in *diagnosticCreateInput) (ports.DiagnosticGrantView, error) {
		return library.Create(ctx, a, in.Body, ports.Mutation{IdempotencyKey: in.IdempotencyKey})
	}))
	huma.Register(api, op("revoke", http.MethodPost, "/diagnostic-grants/{grantID}/revoke"), diagnosticHandler(library, func(ctx context.Context, a domain.Actor, in *diagnosticRevokeInput) (ports.DiagnosticGrantView, error) {
		return library.Revoke(ctx, a, in.GrantID, ports.Mutation{IdempotencyKey: in.IdempotencyKey, ExpectedRevision: in.ExpectedRevision})
	}))
}
func registerDiagnosticRead(api huma.API, library ports.DiagnosticLibrary) {
	op := func(name, path string) huma.Operation {
		return huma.Operation{OperationID: "ai-admin-workspace-diagnostics-" + name, Method: http.MethodGet, Path: "/api/v1/admin/workspace/diagnostic-grants/{grantID}" + path, Tags: []string{"workspace-diagnostics"}, Errors: []int{400, 401, 403, 404, 503}}
	}
	huma.Register(api, op("content", "/content"), diagnosticHandler(library, func(ctx context.Context, a domain.Actor, in *DiagnosticGrantIDParams) (ports.DiagnosticContent, error) {
		return library.Content(ctx, a, in.GrantID)
	}))
	read := op("file", "/files/{fileID}/content")
	read.Responses = map[string]*huma.Response{"200": {Description: "Currently consented file bytes", Content: map[string]*huma.MediaType{"application/octet-stream": {Schema: &huma.Schema{Type: "string", Format: "binary"}}}}}
	huma.Register(api, read, func(ctx context.Context, in *diagnosticFileInput) (*assetContentOutput, error) {
		a, e := workspaceActorFromContext(ctx)
		if e != nil {
			return nil, e
		}
		if library == nil {
			return nil, httpx.ErrUnavailable
		}
		v, e := library.ReadFile(ctx, a, in.GrantID, in.FileID, in.Variant)
		if e != nil {
			return nil, mapServiceError(e)
		}
		return &assetContentOutput{ContentType: v.ContentType, CacheControl: "private, no-store", NoSniff: "nosniff", ContentDisposition: mime.FormatMediaType("attachment", map[string]string{"filename": v.Name}), Body: func(c huma.Context) { _, _ = c.BodyWriter().Write(v.Data) }}, nil
	})
}
