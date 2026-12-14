package ports

import (
	"context"
	"time"
	"xiaodou/dai/internal/ai/workspace/domain"
)

type ImageRetentionPolicy struct {
	Hours int `json:"hours" minimum:"1" maximum:"720" doc:"生成图片保留小时数，默认24；仅影响新任务，保存成果不延长到期时间"`
}
type ImageRetentionStore interface {
	ImageRetention(context.Context) (ImageRetentionPolicy, error)
	SetImageRetention(context.Context, ImageRetentionPolicy, string) error
}
type ImageRetention interface {
	Get(context.Context, domain.Actor) (ImageRetentionPolicy, error)
	Update(context.Context, domain.Actor, ImageRetentionPolicy) (ImageRetentionPolicy, error)
	TTL(context.Context) (time.Duration, error)
}
