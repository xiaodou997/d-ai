package filestore

import (
	"context"
	"os"
	"time"

	"github.com/google/uuid"
)

type privateWebTaskKey struct{}

// WithPrivateWebTask is only used by the authenticated, durable web worker.
// Public API callers cannot supply this context value.
func WithPrivateWebTask(ctx context.Context, id string) context.Context {
	if u, e := uuid.Parse(id); e == nil {
		return context.WithValue(ctx, privateWebTaskKey{}, u.String())
	}
	return ctx
}
func privateWebTask(ctx context.Context) string {
	id, _ := ctx.Value(privateWebTaskKey{}).(string)
	return id
}

// OpenWebTask requires a current task-owner check at the call site. The
// independent file binding and expiry also apply to metadata-only reads.
func (s *Service) OpenWebTask(ctx context.Context, ref, taskID string) (*os.File, string, int64, error) {
	id, err := assetID(ref)
	if err != nil {
		return nil, "", 0, os.ErrNotExist
	}
	a, err := s.repo.assetByID(ctx, id)
	if err != nil || !a.privateWeb || a.webTaskID != taskID || !a.expiresAt.After(time.Now()) {
		return nil, "", 0, os.ErrNotExist
	}
	f, err := os.Open(s.pathFor(a.storageKey))
	return f, a.contentType, s.maxBytes, err
}

// WithImageExpiry carries a trusted task deadline into image normalization.
// Saved/published bytes must never start a new retention period.
type imageExpiryKey struct{}

func WithImageExpiry(ctx context.Context, expires *time.Time) context.Context {
	if expires == nil {
		return ctx
	}
	return context.WithValue(ctx, imageExpiryKey{}, *expires)
}
func imageExpiry(ctx context.Context) (time.Time, bool) {
	expiry, ok := ctx.Value(imageExpiryKey{}).(time.Time)
	return expiry, ok
}
