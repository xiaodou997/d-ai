package identity

import "context"

type workspaceThreadKey struct{}

// WithWorkspaceThread binds a server-authorized conversation. Never populate
// this from caller-provided conversation IDs or HTTP headers.
func WithWorkspaceThread(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, workspaceThreadKey{}, id)
}
func WorkspaceThread(ctx context.Context) string {
	id, _ := ctx.Value(workspaceThreadKey{}).(string)
	return id
}
