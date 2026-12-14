package transport

import (
	"context"
	"mime"
	"net/http"
	"net/url"

	"github.com/danielgtaylor/huma/v2"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
	"xiaodou/dai/libs/go/httpx"
)

type assetUploadInput struct {
	AssistantMutationHeaders
	Name        string `header:"X-File-Name" required:"true" maxLength:"2160" doc:"UTF-8 filename encoded with encodeURIComponent; decoded limit is 180 characters"`
	ContentType string `header:"Content-Type" required:"true"`
	RawBody     []byte `contentType:"image/png"`
}
type AssetIDParams struct {
	FileID string `path:"fileID" format:"uuid"`
}
type artifactIDInput struct {
	ArtifactID string `path:"artifactID" format:"uuid"`
}
type AssetReadInput struct {
	AssetIDParams
	Variant  string `query:"variant" default:"original" enum:"original,preview"`
	Download bool   `query:"download"`
}
type artifactSaveInput struct {
	AssistantMutationHeaders
	Body ports.SaveArtifact
}
type assetFileOutput struct{ Body ports.FileView }
type artifactOutput struct{ Body ports.ArtifactView }
type assetFilesOutput struct{ Body ports.Page[ports.FileView] }
type artifactsOutput struct {
	Body ports.Page[ports.ArtifactView]
}
type assetDeletedOutput struct {
	Body struct {
		Deleted bool `json:"deleted"`
	}
}
type assetContentOutput struct {
	ContentType        string `header:"Content-Type"`
	CacheControl       string `header:"Cache-Control"`
	ContentDisposition string `header:"Content-Disposition"`
	NoSniff            string `header:"X-Content-Type-Options"`
	Body               func(huma.Context)
}

func registerAssetRoutes(api huma.API, library ports.AssetLibrary, prefix, role string) {
	op := func(name, method, path string) huma.Operation {
		return huma.Operation{OperationID: "ai-" + role + "-workspace-assets-" + name, Method: method, Path: prefix + path, Tags: []string{"workspace-assets"}, Errors: []int{400, 401, 403, 404, 409, 413, 503}}
	}
	actor := func(ctx context.Context) (domain.Actor, error) {
		a, err := workspaceActorFromContext(ctx)
		if err != nil {
			return a, err
		}
		if library == nil {
			return a, httpx.ErrUnavailable
		}
		return a, nil
	}
	upload := op("upload", http.MethodPost, "/files")
	upload.MaxBodyBytes = 64 << 20
	upload.RequestBody = &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{}}
	for _, typ := range []string{"image/png", "image/jpeg", "image/webp", "text/plain", "text/markdown"} {
		upload.RequestBody.Content[typ] = &huma.MediaType{Schema: &huma.Schema{Type: "string", Format: "binary"}}
	}
	upload.DefaultStatus = 202
	huma.Register(api, upload, func(ctx context.Context, in *assetUploadInput) (*assetFileOutput, error) {
		a, e := actor(ctx)
		if e != nil {
			return nil, e
		}
		name, e := url.PathUnescape(in.Name)
		if e != nil {
			return nil, huma.Error400BadRequest("invalid X-File-Name encoding")
		}
		v, e := library.Upload(ctx, a, name, in.ContentType, in.RawBody, ports.Mutation{IdempotencyKey: in.IdempotencyKey})
		if e != nil {
			return nil, mapServiceError(e)
		}
		return &assetFileOutput{Body: v}, nil
	})
	huma.Register(api, op("files", http.MethodGet, "/files"), func(ctx context.Context, in *AssistantPageParams) (*assetFilesOutput, error) {
		a, e := actor(ctx)
		if e != nil {
			return nil, e
		}
		v, e := library.Files(ctx, a, ports.PageRequest{Cursor: in.Cursor, Limit: in.Limit})
		if e != nil {
			return nil, mapServiceError(e)
		}
		return &assetFilesOutput{Body: v}, nil
	})
	huma.Register(api, op("file", http.MethodGet, "/files/{fileID}"), func(ctx context.Context, in *AssetIDParams) (*assetFileOutput, error) {
		a, e := actor(ctx)
		if e != nil {
			return nil, e
		}
		v, e := library.File(ctx, a, in.FileID)
		if e != nil {
			return nil, mapServiceError(e)
		}
		return &assetFileOutput{Body: v}, nil
	})
	read := op("content", http.MethodGet, "/files/{fileID}/content")
	read.Responses = map[string]*huma.Response{"200": {Description: "Authenticated file bytes", Content: map[string]*huma.MediaType{"application/octet-stream": {Schema: &huma.Schema{Type: "string", Format: "binary"}}}}}
	huma.Register(api, read, func(ctx context.Context, in *AssetReadInput) (*assetContentOutput, error) {
		a, e := actor(ctx)
		if e != nil {
			return nil, e
		}
		v, e := library.Read(ctx, a, in.FileID, in.Variant)
		if e != nil {
			return nil, mapServiceError(e)
		}
		disposition := "inline"
		if in.Download {
			disposition = "attachment"
		}
		return &assetContentOutput{ContentType: v.ContentType, CacheControl: "private, no-store", NoSniff: "nosniff", ContentDisposition: mime.FormatMediaType(disposition, map[string]string{"filename": v.Name}), Body: func(c huma.Context) { _, _ = c.BodyWriter().Write(v.Data) }}, nil
	})
	huma.Register(api, op("delete-file", http.MethodDelete, "/files/{fileID}"), func(ctx context.Context, in *AssetIDParams) (*assetDeletedOutput, error) {
		a, e := actor(ctx)
		if e != nil {
			return nil, e
		}
		if e = library.DeleteFile(ctx, a, in.FileID); e != nil {
			return nil, mapServiceError(e)
		}
		out := &assetDeletedOutput{}
		out.Body.Deleted = true
		return out, nil
	})
	save := op("save", http.MethodPost, "/artifacts")
	save.DefaultStatus = 202
	huma.Register(api, save, func(ctx context.Context, in *artifactSaveInput) (*artifactOutput, error) {
		a, e := actor(ctx)
		if e != nil {
			return nil, e
		}
		v, e := library.Save(ctx, a, in.Body, ports.Mutation{IdempotencyKey: in.IdempotencyKey})
		if e != nil {
			return nil, mapServiceError(e)
		}
		return &artifactOutput{Body: v}, nil
	})
	huma.Register(api, op("artifacts", http.MethodGet, "/artifacts"), func(ctx context.Context, in *AssistantPageParams) (*artifactsOutput, error) {
		a, e := actor(ctx)
		if e != nil {
			return nil, e
		}
		v, e := library.Artifacts(ctx, a, ports.PageRequest{Cursor: in.Cursor, Limit: in.Limit})
		if e != nil {
			return nil, mapServiceError(e)
		}
		return &artifactsOutput{Body: v}, nil
	})
	huma.Register(api, op("artifact", http.MethodGet, "/artifacts/{artifactID}"), func(ctx context.Context, in *artifactIDInput) (*artifactOutput, error) {
		a, e := actor(ctx)
		if e != nil {
			return nil, e
		}
		v, e := library.Artifact(ctx, a, in.ArtifactID)
		if e != nil {
			return nil, mapServiceError(e)
		}
		return &artifactOutput{Body: v}, nil
	})
	huma.Register(api, op("delete-artifact", http.MethodDelete, "/artifacts/{artifactID}"), func(ctx context.Context, in *artifactIDInput) (*assetDeletedOutput, error) {
		a, e := actor(ctx)
		if e != nil {
			return nil, e
		}
		if e = library.DeleteArtifact(ctx, a, in.ArtifactID); e != nil {
			return nil, mapServiceError(e)
		}
		out := &assetDeletedOutput{}
		out.Body.Deleted = true
		return out, nil
	})
}
