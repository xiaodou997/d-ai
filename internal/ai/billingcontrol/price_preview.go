package billingcontrol

import (
	"context"
	"math"
	"strings"

	corebilling "xiaodou/dai/internal/ai/core/billing"
	"xiaodou/dai/internal/ai/domain"
)

// PriceSample contains counts only. A preview never resolves a real request,
// a customer account, an upstream credential or a subscription.
type PriceSample struct {
	InputTokens        int     `json:"input_tokens,omitempty" minimum:"0" maximum:"10000000" doc:"包含缓存读写的输入总量"`
	OutputTokens       int     `json:"output_tokens,omitempty" minimum:"0" maximum:"10000000"`
	CacheReadTokens    int     `json:"cache_read_tokens,omitempty" minimum:"0" maximum:"10000000"`
	CacheWriteTokens   int     `json:"cache_write_tokens,omitempty" minimum:"0" maximum:"10000000"`
	CacheWrite1hTokens int     `json:"cache_write_1h_tokens,omitempty" minimum:"0" maximum:"10000000" doc:"包含在缓存写入总量中的一小时写入"`
	UltraFast          bool    `json:"ultra_fast,omitempty"`
	ImageCount         int     `json:"image_count,omitempty" minimum:"0" maximum:"1000"`
	VideoSeconds       float64 `json:"video_seconds,omitempty" minimum:"0" maximum:"86400"`
	Resolution         string  `json:"resolution,omitempty" maxLength:"64" doc:"图片宽x高或 auto，视频使用规格名。留空试算默认价"`
}

type PriceQuote struct {
	CostMicro    int64  `json:"cost_micro" doc:"一次请求的 1 倍目录价，微美元，按结算规则舍入"`
	TokenTier    int    `json:"token_tier,omitempty" doc:"命中的输入档位，从 1 开始"`
	Resolution   string `json:"resolution,omitempty" doc:"图片或视频实际命中的规格，未命中时使用默认价"`
	DefaultPrice bool   `json:"default_price,omitempty"`
}

type PricePreview struct {
	Current       *PriceQuote `json:"current,omitempty"`
	Proposed      PriceQuote  `json:"proposed"`
	DeltaMicro    *int64      `json:"delta_micro,omitempty" doc:"新价格减当前价格，只有两侧可计价时返回"`
	CurrentStatus string      `json:"current_status" enum:"available,missing_entry,missing_ultra_fast"`
	BoundGroups   int         `json:"bound_groups" doc:"整张表关联的分组数，包含已停用分组"`
	BoundAccounts int         `json:"bound_accounts" doc:"平台表关联的上游账号数"`
	BoundPools    int         `json:"bound_pools" doc:"平台表关联的凭证池数"`
}

func (s *Service) PreviewEntry(ctx context.Context, entry domain.PriceBookEntry, sample PriceSample) (PricePreview, error) {
	return s.previewEntry(ctx, domain.PriceBookOwnerPlatform, "", entry, sample)
}

func (s *Service) PreviewTenantEntry(ctx context.Context, tenantID string, entry domain.PriceBookEntry, sample PriceSample) (PricePreview, error) {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" {
		return PricePreview{}, domain.ErrNotFound
	}
	return s.previewEntry(ctx, domain.PriceBookOwnerTenant, tenantID, entry, sample)
}

func (s *Service) previewEntry(ctx context.Context, owner domain.PriceBookOwnerType, tenantID string, entry domain.PriceBookEntry, sample PriceSample) (PricePreview, error) {
	if err := validateEntry(entry); err != nil {
		return PricePreview{}, err
	}
	sample.Resolution = strings.TrimSpace(sample.Resolution)
	if err := validatePriceSample(entry, sample); err != nil {
		return PricePreview{}, err
	}
	if err := s.requireOwner(ctx, entry.PriceBookID, owner, tenantID); err != nil {
		return PricePreview{}, err
	}
	return s.repo.PreviewPrice(ctx, tenantID, entry, sample)
}

func validatePriceSample(entry domain.PriceBookEntry, sample PriceSample) error {
	invalid := func(msg string) error { return domain.NewValidationError("sample", msg) }
	hasTokens := sample.UltraFast
	for _, n := range []int{sample.InputTokens, sample.OutputTokens, sample.CacheReadTokens, sample.CacheWriteTokens, sample.CacheWrite1hTokens} {
		if n < 0 || n > 10_000_000 {
			return invalid("Token 用量应在 0 到 1000 万之间")
		}
		hasTokens = hasTokens || n > 0
	}
	if len([]rune(sample.Resolution)) > 64 {
		return invalid("规格名过长")
	}
	switch entry.CapabilityType {
	case "chat", "embedding", "rerank":
		if sample.ImageCount != 0 || sample.VideoSeconds != 0 || sample.Resolution != "" ||
			sample.InputTokens+sample.OutputTokens == 0 {
			return invalid("请填写本次请求的输入或输出 Token 数")
		}
		if sample.CacheReadTokens+sample.CacheWriteTokens > sample.InputTokens ||
			sample.CacheWrite1hTokens > sample.CacheWriteTokens {
			return invalid("缓存读写不能超过输入总量，1 小时写入不能超过写入总量")
		}
		if sample.UltraFast {
			if _, ok := corebilling.UltraFastTiers(entry.TokenPriceTiers); !ok || entry.CapabilityType != "chat" {
				return invalid("请先为所有档位配置 Ultra Fast 价格")
			}
		}
	case "image":
		if hasTokens || sample.VideoSeconds != 0 || sample.ImageCount < 1 || sample.ImageCount > 1000 {
			return invalid("请填写 1 到 1000 张图片")
		}
		if _, ok := corebilling.ClassifyOpenAIImagePriceTier(sample.Resolution); !ok && sample.Resolution != "" {
			return invalid("图片规格请填写受支持的宽x高或 auto")
		}
	case "video":
		if hasTokens || sample.ImageCount != 0 || sample.VideoSeconds <= 0 || sample.VideoSeconds > 86400 || math.IsNaN(sample.VideoSeconds) {
			return invalid("视频时长需要大于 0 秒且不超过 24 小时")
		}
	default:
		return invalid("该能力暂不支持价格试算")
	}
	return nil
}
