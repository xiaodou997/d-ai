package postgres

import (
	"context"
	"errors"

	"xiaodou/dai/internal/ai/billingcontrol"
	corebilling "xiaodou/dai/internal/ai/core/billing"
	"xiaodou/dai/internal/ai/domain"
)

// PreviewPrice is a read-only projection. It uses the same tariff selection,
// exact cost arithmetic and final micro-dollar rounding as Calculate.
func (r *PriceBookRepo) PreviewPrice(ctx context.Context, tenantID string, proposed domain.PriceBookEntry, sample billingcontrol.PriceSample) (billingcontrol.PricePreview, error) {
	var result billingcontrol.PricePreview
	quote, err := quoteSample(proposed, sample)
	if err != nil {
		return result, err
	}
	result.Proposed = quote
	current, err := r.GetEntry(ctx, proposed.PriceBookID, proposed.ModelCode, proposed.CapabilityType)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		result.CurrentStatus = "missing_entry"
	case err != nil:
		return result, err
	default:
		previous, err := quoteSample(current, sample)
		if errors.Is(err, errMissingPremiumRates) {
			result.CurrentStatus = "missing_ultra_fast"
		} else if err != nil {
			return result, err
		} else {
			delta := quote.CostMicro - previous.CostMicro
			result.CurrentStatus = "available"
			result.Current = &previous
			result.DeltaMicro = &delta
		}
	}
	id, err := akUUID(proposed.PriceBookID)
	if err != nil {
		return result, err
	}
	// Only report bindings for the caller's own book. Group membership and
	// upstream identities are not part of this projection.
	if tenantID != "" {
		err = r.pool.QueryRow(ctx, `SELECT count(*) FROM ai_groups WHERE retail_price_book_id=$1 AND tenant_id=$2`, id, tenantID).Scan(&result.BoundGroups)
	} else {
		err = r.pool.QueryRow(ctx, `SELECT
            (SELECT count(*) FROM ai_groups WHERE retail_price_book_id=$1),
            (SELECT count(*) FROM ai_upstream_accounts WHERE price_book_id=$1),
            (SELECT count(*) FROM ai_credential_pools WHERE price_book_id=$1)`, id).
			Scan(&result.BoundGroups, &result.BoundAccounts, &result.BoundPools)
	}
	return result, err
}

var errMissingPremiumRates = errors.New("missing Ultra Fast prices")

func quoteSample(entry domain.PriceBookEntry, sample billingcontrol.PriceSample) (billingcontrol.PriceQuote, error) {
	var quote billingcontrol.PriceQuote
	usage := domain.TokenUsage{
		PromptTokens: sample.InputTokens, CompletionTokens: sample.OutputTokens,
		CacheReadTokens: sample.CacheReadTokens, CacheWriteTokens: sample.CacheWriteTokens,
		CacheWrite1hTokens: sample.CacheWrite1hTokens, ImageCount: sample.ImageCount,
		VideoSeconds: sample.VideoSeconds,
	}
	if sample.UltraFast {
		tiers, ok := corebilling.UltraFastTiers(entry.TokenPriceTiers)
		if !ok {
			return quote, errMissingPremiumRates
		}
		entry.TokenPriceTiers = tiers
	}
	capability := domain.CapabilityType(entry.CapabilityType)
	var prices []domain.ResolutionUSDPrice
	var resolution string
	switch capability {
	case domain.CapabilityImage:
		usage.ImageResolution = sample.Resolution
		resolution, _ = corebilling.ClassifyOpenAIImagePriceTier(sample.Resolution)
		prices = entry.ImagePrices
	case domain.CapabilityVideo:
		usage.VideoResolution = sample.Resolution
		resolution, prices = sample.Resolution, entry.VideoPrices
	}
	lines, err := priceBreakdownForCapability(usage, entry, capability)
	if err != nil {
		return quote, err
	}
	quote.CostMicro = costLineFromBreakdown(lines, 1).CostMicro
	if lines.TokenPriceTierIndex != nil {
		quote.TokenTier = *lines.TokenPriceTierIndex + 1
	} else {
		for _, p := range prices {
			if resolution != "" && p.Resolution == resolution {
				quote.Resolution = resolution
				break
			}
		}
		quote.DefaultPrice = quote.Resolution == ""
	}
	return quote, nil
}
