package transport

import (
	"context"
	"github.com/danielgtaylor/huma/v2"
	"net/http"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
	"xiaodou/dai/libs/go/httpx"
)

type PresentationIDParams struct {
	PresentationID string `path:"presentationID" format:"uuid"`
}
type presentationGetInput struct {
	PresentationIDParams
	Revision int64 `query:"revision" minimum:"0"`
}
type presentationCreateInput struct {
	AssistantMutationHeaders
	Body ports.PresentationWrite
}
type presentationSaveInput struct {
	PresentationIDParams
	AssistantMutationHeaders
	AssistantRevisionHeader
	Body ports.PresentationWrite
}

type presentationOutput[T any] struct {
	CacheControl string `header:"Cache-Control"`
	Body         T
}

func presentationHandler[I, O any](library ports.PresentationLibrary, fn func(context.Context, domain.Actor, *I) (O, error)) func(context.Context, *I) (*presentationOutput[O], error) {
	return func(ctx context.Context, in *I) (*presentationOutput[O], error) {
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
		return &presentationOutput[O]{CacheControl: "private, no-store", Body: v}, nil
	}
}
func registerPresentationRoutes(api huma.API, library ports.PresentationLibrary) {
	op := func(name, method, path string) huma.Operation {
		return huma.Operation{OperationID: "ai-user-workspace-presentations-" + name, Method: method, Path: "/api/v1/users/me/workspace/presentations" + path, Tags: []string{"workspace-presentations"}, MaxBodyBytes: 10 << 20, Errors: []int{400, 401, 403, 404, 409, 413, 503}}
	}
	huma.Register(api, op("list", http.MethodGet, ""), presentationHandler(library, func(ctx context.Context, a domain.Actor, in *AssistantPageParams) (ports.Page[ports.PresentationSummary], error) {
		return library.Presentations(ctx, a, ports.PageRequest{Cursor: in.Cursor, Limit: in.Limit})
	}))
	huma.Register(api, op("get", http.MethodGet, "/{presentationID}"), presentationHandler(library, func(ctx context.Context, a domain.Actor, in *presentationGetInput) (ports.Presentation, error) {
		return library.Presentation(ctx, a, in.PresentationID, in.Revision)
	}))
	huma.Register(api, op("create", http.MethodPost, ""), presentationHandler(library, func(ctx context.Context, a domain.Actor, in *presentationCreateInput) (ports.PresentationSummary, error) {
		return library.SavePresentation(ctx, a, "", in.Body, ports.Mutation{IdempotencyKey: in.IdempotencyKey})
	}))
	huma.Register(api, op("save", http.MethodPut, "/{presentationID}"), presentationHandler(library, func(ctx context.Context, a domain.Actor, in *presentationSaveInput) (ports.PresentationSummary, error) {
		return library.SavePresentation(ctx, a, in.PresentationID, in.Body, ports.Mutation{IdempotencyKey: in.IdempotencyKey, ExpectedRevision: in.ExpectedRevision})
	}))
	huma.Register(api, op("versions", http.MethodGet, "/{presentationID}/versions"), presentationHandler(library, func(ctx context.Context, a domain.Actor, in *PresentationIDParams) ([]ports.PresentationSummary, error) {
		return library.PresentationVersions(ctx, a, in.PresentationID)
	}))
}
