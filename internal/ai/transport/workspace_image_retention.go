package transport

import (
	"context"
	"github.com/danielgtaylor/huma/v2"
	"net/http"
	"xiaodou/dai/internal/ai/workspace/ports"
	"xiaodou/dai/libs/go/httpx"
)

type imageRetentionOutput struct{ Body ports.ImageRetentionPolicy }
type imageRetentionInput struct{ Body ports.ImageRetentionPolicy }

func registerImageRetention(api huma.API, service ports.ImageRetention) {
	op := func(name, method string) huma.Operation {
		return huma.Operation{OperationID: "ai-admin-image-retention-" + name, Method: method, Path: "/api/v1/admin/workspace/image-retention", Tags: []string{"workspace-assets"}, Errors: []int{400, 401, 403, 503}}
	}
	huma.Register(api, op("get", http.MethodGet), func(ctx context.Context, _ *struct{}) (*imageRetentionOutput, error) {
		a, e := workspaceActorFromContext(ctx)
		if e != nil {
			return nil, e
		}
		if service == nil {
			return nil, httpx.ErrUnavailable
		}
		p, e := service.Get(ctx, a)
		if e != nil {
			return nil, mapServiceError(e)
		}
		return &imageRetentionOutput{Body: p}, nil
	})
	huma.Register(api, op("update", http.MethodPut), func(ctx context.Context, in *imageRetentionInput) (*imageRetentionOutput, error) {
		a, e := workspaceActorFromContext(ctx)
		if e != nil {
			return nil, e
		}
		if service == nil {
			return nil, httpx.ErrUnavailable
		}
		p, e := service.Update(ctx, a, in.Body)
		if e != nil {
			return nil, mapServiceError(e)
		}
		return &imageRetentionOutput{Body: p}, nil
	})
}
