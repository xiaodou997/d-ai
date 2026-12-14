package application

import (
	"context"
	"time"
	aierrors "xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/workspace/domain"
	"xiaodou/dai/internal/ai/workspace/ports"
)

type ImageRetentionService struct{ store ports.ImageRetentionStore }

func NewImageRetentionService(store ports.ImageRetentionStore) *ImageRetentionService {
	return &ImageRetentionService{store: store}
}
func validImageRetention(p ports.ImageRetentionPolicy) error {
	if p.Hours < 1 || p.Hours > 720 {
		return aierrors.NewValidationError("hours", "image retention must be between 1 and 720 hours")
	}
	return nil
}
func (s *ImageRetentionService) Get(ctx context.Context, a domain.Actor) (ports.ImageRetentionPolicy, error) {
	if !a.IsPlatform() {
		return ports.ImageRetentionPolicy{}, aierrors.ErrForbidden
	}
	p, e := s.store.ImageRetention(ctx)
	if e == nil {
		e = validImageRetention(p)
	}
	return p, e
}
func (s *ImageRetentionService) Update(ctx context.Context, a domain.Actor, p ports.ImageRetentionPolicy) (ports.ImageRetentionPolicy, error) {
	if !a.IsPlatform() {
		return ports.ImageRetentionPolicy{}, aierrors.ErrForbidden
	}
	if e := validImageRetention(p); e != nil {
		return ports.ImageRetentionPolicy{}, e
	}
	return p, s.store.SetImageRetention(ctx, p, a.UserID)
}

// Read the persisted policy on every new task. Running tasks keep their deadline.
func (s *ImageRetentionService) TTL(ctx context.Context) (time.Duration, error) {
	p, e := s.store.ImageRetention(ctx)
	if e != nil {
		return 0, e
	}
	if e = validImageRetention(p); e != nil {
		return 0, e
	}
	return time.Duration(p.Hours) * time.Hour, nil
}
