package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"xiaodou/dai/internal/ai/billingcontrol"
	corebilling "xiaodou/dai/internal/ai/core/billing"
	dbgen "xiaodou/dai/internal/ai/db/gen"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/serving"
	"xiaodou/dai/internal/ai/subscription"
)

// PriceBookBiller resolves two independent ledgers from the same price-book
// format. Tenant charge uses the winning upstream resource's book and
// multiplier. User retail uses the tenant group's book and effective user
// multiplier. These multipliers are never multiplied together.
type PriceBookBiller struct {
	pricingReads
	pool *translatingPool
}

func NewPriceBookBiller(svc *billingcontrol.Service, q *dbgen.Queries, pool *pgxpool.Pool) *PriceBookBiller {
	return &PriceBookBiller{pool: newTranslatingPool(pool), pricingReads: pricingReads{
		price: func(ctx context.Context, k priceLookup) (domain.PriceBookEntry, error) {
			return svc.GetEntry(ctx, k.book, k.model, k.capability)
		},
		group: q.GetUserGroup,
	}}
}

var _ serving.BillingSnapshotResolver = (*PriceBookBiller)(nil)

// EnsureSellable rejects models that have no complete retail and account-side
// pricing path within the tenant's own active groups.
func (b *PriceBookBiller) EnsureSellable(ctx context.Context, tenantID, modelCode, forcedGroupID string) error {
	const q = `
		SELECT EXISTS(
		  SELECT 1
		  FROM ai_groups g
		  JOIN ai_group_targets gt ON gt.group_id = g.id AND gt.status = 'active'
		  JOIN ai_upstream_models um
		    ON um.upstream_kind = gt.target_kind
		   AND um.upstream_id = gt.target_id
		   AND um.model_code = $2
		   AND um.status = 'active'
		  JOIN ai_price_book_entries e
		    ON e.price_book_id = g.retail_price_book_id
		   AND e.model_code = um.model_code
		   AND e.capability_type = um.capability_type
		  LEFT JOIN ai_upstream_accounts a
		    ON gt.target_kind = 'direct_upstream' AND a.id = gt.target_id
		  LEFT JOIN ai_credential_pools cp
		    ON gt.target_kind = 'oauth_pool' AND cp.id = gt.target_id
		  JOIN ai_price_book_entries account_entry
		    ON account_entry.price_book_id = COALESCE(a.price_book_id, cp.price_book_id)
		   AND account_entry.model_code = um.model_code
		   AND account_entry.capability_type = um.capability_type
		  WHERE g.status = 'active'
		    AND g.tenant_id = $1
		    AND ($3 = '' OR g.id = $3::uuid)
		    AND (
		      (gt.target_kind = 'direct_upstream' AND a.status = 'active')
		      OR
		      (gt.target_kind = 'oauth_pool' AND cp.status = 'active')
		    )
		)`
	var ok bool
	if err := b.pool.QueryRow(ctx, q, tenantID, modelCode, forcedGroupID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return domain.ErrNotFound
	}
	return nil
}

// PrepareBilling resolves price books and all multiplier overrides for one
// candidate before upstream execution.
func (b pricingReads) PrepareBilling(ctx context.Context, req *serving.Request, cand *domain.RouteCandidate) (domain.BillingSnapshot, error) {
	subject := req.RuntimeSubject()
	if subject == nil || subject.TenantID == "" || cand == nil {
		return domain.BillingSnapshot{}, errors.New("billing subject and candidate are required")
	}
	if cand.RetailPriceBookID == "" || cand.AccountPriceBookID == "" || cand.ModelCode == "" {
		return domain.BillingSnapshot{}, domain.ErrNotFound
	}
	retailEntry, err := b.price(ctx, priceLookup{cand.RetailPriceBookID, cand.ModelCode, string(cand.CapabilityType)})
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.BillingSnapshot{}, domain.ErrNotFound
		}
		return domain.BillingSnapshot{}, fmt.Errorf("load retail price entry: %w", err)
	}
	accountEntry, err := b.price(ctx, priceLookup{cand.AccountPriceBookID, cand.ModelCode, string(cand.CapabilityType)})
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.BillingSnapshot{}, domain.ErrNotFound
		}
		return domain.BillingSnapshot{}, fmt.Errorf("load account price entry: %w", err)
	}
	if err := validateRuntimeTokenPricing(retailEntry, cand.CapabilityType); err != nil {
		return domain.BillingSnapshot{}, fmt.Errorf("invalid retail price entry: %w", err)
	}
	if err := validateRuntimeTokenPricing(accountEntry, cand.CapabilityType); err != nil {
		return domain.BillingSnapshot{}, fmt.Errorf("invalid account price entry: %w", err)
	}

	var standardRetail, standardAccount []domain.TokenPriceTier
	if req.ServiceTier == domain.ServiceTierUltraFast {
		if !cand.IsPoolRoute() || cand.FixedProviderType != domain.FixedProviderCodex || cand.Protocol != domain.ProtocolOpenAIResponses || cand.CapabilityType != domain.CapabilityChat {
			return domain.BillingSnapshot{}, domain.ErrNotFound
		}
		standardRetail = standardTariff(retailEntry.TokenPriceTiers)
		standardAccount = standardTariff(accountEntry.TokenPriceTiers)
		var ok bool
		retailEntry.TokenPriceTiers, ok = corebilling.UltraFastTiers(retailEntry.TokenPriceTiers)
		if !ok {
			return domain.BillingSnapshot{}, domain.ErrNotFound
		}
		accountEntry.TokenPriceTiers, ok = corebilling.UltraFastTiers(accountEntry.TokenPriceTiers)
		if !ok {
			return domain.BillingSnapshot{}, domain.ErrNotFound
		}
	}
	groupName := cand.GroupName
	if groupName == "" {
		groupName = cand.GroupID
	}
	snapshot := domain.BillingSnapshot{
		StandardRetailTiers: standardRetail, StandardAccountTiers: standardAccount,
		RetailEntry:                retailEntry,
		AccountEntry:               accountEntry,
		GroupName:                  groupName,
		GroupDefaultUserMultiplier: cand.GroupDefaultUserMultiplier,
		EffectiveUserMultiplier:    cand.GroupDefaultUserMultiplier,
		ServiceTier:                billingServiceTier(req),
	}

	if runtimeSubjectOwnerType(subject) == domain.OwnerUser {
		userMultiplier := cand.GroupDefaultUserMultiplier
		if cand.GroupID != "" && subject.UserID != "" {
			userGroup, err := b.group(ctx, dbgen.GetUserGroupParams{
				TenantID: subject.TenantID,
				UserID:   subject.UserID,
				GroupID:  mustParseUUID(cand.GroupID),
			})
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return domain.BillingSnapshot{}, fmt.Errorf("load user group pricing: %w", err)
			}
			if err == nil && userGroup.UserMultiplierOverride.Valid {
				userMultiplier = numericToFloat(userGroup.UserMultiplierOverride)
				snapshot.UserMultiplierOverride = floatPtr(userMultiplier)
			}
		}
		snapshot.EffectiveUserMultiplier = userMultiplier
	}
	cand.EstimatedCostMicro = estimateRouteCost(req, cand, snapshot)
	return snapshot, nil
}

func validateRuntimeTokenPricing(entry domain.PriceBookEntry, routedCapability domain.CapabilityType) error {
	if corebilling.IsTokenPricedCapability(string(routedCapability)) {
		return corebilling.ValidateTokenPriceTiers(entry.TokenPriceTiers)
	}
	return nil
}

// Calculate applies actual usage to the immutable snapshot selected for the
// winning route. It performs no database or network reads.
func (b *PriceBookBiller) Calculate(_ context.Context, req *serving.Request) (domain.BillingResult, error) {
	if req == nil || req.Candidate == nil {
		return domain.BillingResult{}, errors.New("billing candidate is required")
	}
	snapshot, ok := req.BillingSnapshots[req.Candidate.Key()]
	if !ok {
		return domain.BillingResult{}, errors.New("billing snapshot is missing for winning route")
	}
	if req.ServiceTier == domain.ServiceTierUltraFast && snapshot.ServiceTier != req.ServiceTier {
		return domain.BillingResult{}, errors.New("Ultra Fast billing snapshot is missing")
	}
	var receipt *domain.ServiceTierReceipt
	if req.Candidate.Protocol == domain.ProtocolOpenAIResponses || req.Candidate.Protocol == domain.ProtocolOpenAIChat {
		r := reconcileServiceTier(snapshot.ServiceTier, req.UsageEvidence.ReportedServiceTier)
		if snapshot.ServiceTier == domain.ServiceTierUltraFast && r.Settled != domain.ServiceTierUltraFast {
			if len(snapshot.StandardRetailTiers) == 0 || len(snapshot.StandardAccountTiers) == 0 {
				return domain.BillingResult{}, errors.New("standard tariff missing for confirmed service tier downgrade")
			}
			snapshot.AccountEntry.TokenPriceTiers = snapshot.StandardAccountTiers
			snapshot.RetailEntry.TokenPriceTiers = snapshot.StandardRetailTiers
		}
		snapshot.ServiceTier = r.Settled
		receipt = &r
	}
	usage := settlementUsage(req)
	units, unitType := billableUnitsForCapability(usage, req.CapabilityType)
	result := domain.BillingResult{
		BillableUnits: units, BillableUnitType: unitType,
		TierReceipt: receipt, ServiceTier: snapshot.ServiceTier,
		GroupNameSnapshot: snapshot.GroupName, GroupDefaultUserMultiplier: snapshot.GroupDefaultUserMultiplier,
		UserMultiplierOverride: snapshot.UserMultiplierOverride, EffectiveUserMultiplier: snapshot.EffectiveUserMultiplier,
	}
	accountBreakdown, err := priceBreakdownForCapability(usage, snapshot.AccountEntry, req.CapabilityType)
	if err != nil {
		return domain.BillingResult{}, fmt.Errorf("select account price tier: %w", err)
	}
	accountBaseLine := costLineFromBreakdown(accountBreakdown, 1)
	tenantChargeLine := costLineFromBreakdown(
		accountBreakdown,
		req.Candidate.TenantMultiplier,
	)
	result.CatalogBaseMicro = accountBaseLine.CostMicro
	result.TenantPayableMicro = tenantChargeLine.CostMicro
	retailBreakdown, err := priceBreakdownForCapability(usage, snapshot.RetailEntry, req.CapabilityType)
	if err != nil {
		return domain.BillingResult{}, fmt.Errorf("select retail price tier: %w", err)
	}
	result.RetailBaseMicro = costLineFromBreakdown(retailBreakdown, 1).CostMicro
	var userLine *billingCostLine
	if runtimeSubjectOwnerType(req.RuntimeSubject()) == domain.OwnerUser {
		line := costLineFromBreakdown(retailBreakdown, snapshot.EffectiveUserMultiplier)
		result.UserPayableMicro = line.CostMicro
		result.UserChargedMicro = line.CostMicro
		if req.BillingSource == subscription.BillingSourceSubscription {
			result.UserChargedMicro = 0
		}
		result.APIKeyQuotaCostMicro = line.CostMicro
		userLine = &line
	} else {
		result.APIKeyQuotaCostMicro = result.TenantPayableMicro
	}
	result.BillingGroupLabel = fmt.Sprintf("%s · %.4gx", result.GroupNameSnapshot, result.EffectiveUserMultiplier)
	result.BillingBreakdownJSON = marshalBillingBreakdown(result, accountBaseLine, tenantChargeLine, userLine)
	return result, nil
}

func floatPtr(value float64) *float64 { return &value }

// ============================================================================
// Pure billing math (no DB) — extracted for unit testing.
// ============================================================================

type priceLineBreakdown struct {
	InputContextTokens       int      `json:"input_context_tokens"`
	TokenPriceTierIndex      *int     `json:"token_price_tier_index,omitempty"`
	TokenPriceTierUpper      *int     `json:"token_price_tier_up_to_input_tokens"`
	InputTokens              int      `json:"input_tokens"`
	OutputTokens             int      `json:"output_tokens"`
	CacheReadTokens          int      `json:"cache_read_tokens"`
	CacheWriteTokens         int      `json:"cache_write_tokens"`
	CacheWrite1hTokens       int      `json:"cache_write_1h_tokens,omitempty"`
	ReasoningTokens          int      `json:"reasoning_tokens"`
	InputUnitPer1MUSD        float64  `json:"input_unit_price_per_1m_usd"`
	OutputUnitPer1MUSD       float64  `json:"output_unit_price_per_1m_usd"`
	CacheReadUnitPer1MUSD    float64  `json:"cache_read_unit_price_per_1m_usd"`
	CacheWriteUnitPer1MUSD   float64  `json:"cache_write_unit_price_per_1m_usd"`
	CacheWrite1hUnitPer1MUSD *float64 `json:"cache_write_1h_unit_price_per_1m_usd,omitempty"`
	InputCostUSD             float64  `json:"input_cost_usd"`
	OutputCostUSD            float64  `json:"output_cost_usd"`
	CacheReadCostUSD         float64  `json:"cache_read_cost_usd"`
	CacheWriteCostUSD        float64  `json:"cache_write_cost_usd"`
	CacheWrite1hCostUSD      float64  `json:"cache_write_1h_cost_usd,omitempty"`
	TotalUSD                 float64  `json:"total_usd"`
	ImageCount               int      `json:"image_count,omitempty"`
	ImageResolution          string   `json:"image_resolution,omitempty"`
	ImageUnitPriceUSD        float64  `json:"image_unit_price_usd,omitempty"`
	ImageCostUSD             float64  `json:"image_cost_usd,omitempty"`
	VideoSeconds             float64  `json:"video_seconds,omitempty"`
	VideoResolution          string   `json:"video_resolution,omitempty"`
	VideoUnitPriceUSD        float64  `json:"video_unit_price_usd,omitempty"`
	VideoCostUSD             float64  `json:"video_cost_usd,omitempty"`
	totalExact               *big.Rat
}

type billingCostLine struct {
	RawUSD              float64            `json:"raw_usd"`
	AppliedMultiplier   float64            `json:"applied_multiplier"`
	ChargeUSDEquivalent float64            `json:"charge_usd_equivalent"`
	CostMicro           int64              `json:"cost_micro"`
	PriceLines          priceLineBreakdown `json:"price_lines,omitempty"`
}

type billingBreakdownSnapshot struct {
	TierReceipt      *domain.ServiceTierReceipt `json:"tier_receipt,omitempty"`
	Version          int                        `json:"version"`
	ServiceTier      domain.ServiceTier         `json:"service_tier"`
	CatalogBase      billingCostLine            `json:"catalog_base"`
	TenantPayable    billingCostLine            `json:"tenant_payable"`
	UserPayable      *billingCostLine           `json:"user_payable,omitempty"`
	UserChargedMicro int64                      `json:"user_charged_micro"`
	PriceLines       priceLineBreakdown         `json:"price_lines,omitempty"`
}

// pricedMicro converts one usage + price-book entry into micro-USD for one
// billing side and performs one final round-half-up operation.
func pricedMicro(u domain.TokenUsage, e domain.PriceBookEntry, multiplier float64) int64 {
	breakdown, err := priceBreakdown(u, e)
	if err != nil {
		return 0
	}
	return costLineFromBreakdown(
		breakdown,
		multiplier,
	).CostMicro
}

func priceBreakdown(u domain.TokenUsage, e domain.PriceBookEntry) (priceLineBreakdown, error) {
	if u.ImageCount > 0 {
		price := lookupImageUSD(e.ImagePrices, e.ImageDefaultPrice, u.ImageResolution)
		exact := decimalProduct(domain.DecimalRat(price), new(big.Rat).SetInt64(int64(u.ImageCount)))
		total, _ := exact.Float64()
		return priceLineBreakdown{
			TotalUSD:          total,
			ImageCount:        u.ImageCount,
			ImageResolution:   u.ImageResolution,
			ImageUnitPriceUSD: price,
			ImageCostUSD:      total,
			totalExact:        exact,
		}, nil
	}
	if u.VideoSeconds > 0 {
		price := lookupResolutionUSD(e.VideoPrices, e.VideoDefaultPrice, u.VideoResolution)
		exact := decimalProduct(domain.DecimalRat(price), domain.DecimalRat(u.VideoSeconds))
		total, _ := exact.Float64()
		return priceLineBreakdown{
			TotalUSD:          total,
			VideoSeconds:      u.VideoSeconds,
			VideoResolution:   u.VideoResolution,
			VideoUnitPriceUSD: price,
			VideoCostUSD:      total,
			totalExact:        exact,
		}, nil
	}

	tier, tierIndex, err := corebilling.SelectTokenPriceTier(e.TokenPriceTiers, u.PromptTokens)
	if err != nil {
		return priceLineBreakdown{}, err
	}
	inputPrice := tier.InputPerToken
	outputPrice := tier.OutputPerToken
	cacheWrite := tier.CacheWritePerToken
	cacheRead := tier.CacheReadPerToken

	nonCachedIn := u.PromptTokens - u.CacheWriteTokens - u.CacheReadTokens
	cacheWriteTokens := u.CacheWriteTokens
	cacheReadTokens := u.CacheReadTokens
	if u.CacheWrite1hTokens < 0 || u.CacheWrite1hTokens > cacheWriteTokens {
		return priceLineBreakdown{}, fmt.Errorf("one-hour cache writes exceed aggregate cache writes")
	}
	// Keep historical pricebooks unchanged when no TTL-specific price was
	// configured. Do not apply the standard TTL price to an Ultra Fast tier.
	longTokens := 0
	longRate := 0.0
	var longUnit *float64
	if tier.CacheWrite1hPerToken != nil && u.CacheWrite1hTokens > 0 {
		longTokens = u.CacheWrite1hTokens
		longRate = *tier.CacheWrite1hPerToken
		value := longRate * 1_000_000
		longUnit = &value
	}
	defaultWriteTokens := cacheWriteTokens - longTokens
	if nonCachedIn < 0 {
		return priceLineBreakdown{}, fmt.Errorf(
			"cache tokens exceed prompt tokens: prompt=%d cache_write=%d cache_read=%d",
			u.PromptTokens,
			u.CacheWriteTokens,
			u.CacheReadTokens,
		)
	}

	b := priceLineBreakdown{
		InputContextTokens:       u.PromptTokens,
		TokenPriceTierIndex:      &tierIndex,
		TokenPriceTierUpper:      tier.UpToInputTokens,
		InputTokens:              nonCachedIn,
		OutputTokens:             u.CompletionTokens,
		CacheReadTokens:          cacheReadTokens,
		CacheWriteTokens:         cacheWriteTokens,
		CacheWrite1hTokens:       longTokens,
		ReasoningTokens:          u.ReasoningTokens,
		InputUnitPer1MUSD:        inputPrice * 1_000_000,
		OutputUnitPer1MUSD:       outputPrice * 1_000_000,
		CacheReadUnitPer1MUSD:    cacheRead * 1_000_000,
		CacheWriteUnitPer1MUSD:   cacheWrite * 1_000_000,
		CacheWrite1hUnitPer1MUSD: longUnit,
		InputCostUSD:             float64(nonCachedIn) * inputPrice,
		OutputCostUSD:            float64(u.CompletionTokens) * outputPrice,
		CacheReadCostUSD:         float64(cacheReadTokens) * cacheRead,
		CacheWriteCostUSD:        float64(defaultWriteTokens)*cacheWrite + float64(longTokens)*longRate,
		CacheWrite1hCostUSD:      float64(longTokens) * longRate,
	}
	b.totalExact = new(big.Rat)
	addDecimalTokenCost(b.totalExact, nonCachedIn, inputPrice)
	addDecimalTokenCost(b.totalExact, u.CompletionTokens, outputPrice)
	addDecimalTokenCost(b.totalExact, cacheReadTokens, cacheRead)
	addDecimalTokenCost(b.totalExact, defaultWriteTokens, cacheWrite)
	addDecimalTokenCost(b.totalExact, longTokens, longRate)
	b.TotalUSD, _ = b.totalExact.Float64()
	return b, nil
}

func priceBreakdownForCapability(u domain.TokenUsage, e domain.PriceBookEntry, capability domain.CapabilityType) (priceLineBreakdown, error) {
	switch capability {
	case domain.CapabilityImage:
		price := lookupImageUSD(e.ImagePrices, e.ImageDefaultPrice, u.ImageResolution)
		exact := decimalProduct(domain.DecimalRat(price), new(big.Rat).SetInt64(int64(u.ImageCount)))
		total, _ := exact.Float64()
		return priceLineBreakdown{
			TotalUSD:          total,
			ImageCount:        u.ImageCount,
			ImageResolution:   u.ImageResolution,
			ImageUnitPriceUSD: price,
			ImageCostUSD:      total,
			totalExact:        exact,
		}, nil
	case domain.CapabilityVideo:
		price := lookupResolutionUSD(e.VideoPrices, e.VideoDefaultPrice, u.VideoResolution)
		exact := decimalProduct(domain.DecimalRat(price), domain.DecimalRat(u.VideoSeconds))
		total, _ := exact.Float64()
		return priceLineBreakdown{
			TotalUSD:          total,
			VideoSeconds:      u.VideoSeconds,
			VideoResolution:   u.VideoResolution,
			VideoUnitPriceUSD: price,
			VideoCostUSD:      total,
			totalExact:        exact,
		}, nil
	default:
		return priceBreakdown(u, e)
	}
}

func costLineFromBreakdown(b priceLineBreakdown, appliedMultiplier float64) billingCostLine {
	if appliedMultiplier < 0 {
		appliedMultiplier = 1
	}
	totalExact := b.totalExact
	if totalExact == nil {
		totalExact = domain.DecimalRat(b.TotalUSD)
	}
	microExact := new(big.Rat).Set(totalExact)
	microExact.Mul(microExact, domain.DecimalRat(appliedMultiplier))
	microExact.Mul(microExact, new(big.Rat).SetInt64(domain.MicroUSDPerUSD))
	chargeUSD := b.TotalUSD * appliedMultiplier
	return billingCostLine{
		RawUSD:              b.TotalUSD,
		AppliedMultiplier:   appliedMultiplier,
		ChargeUSDEquivalent: chargeUSD,
		CostMicro:           domain.RoundHalfUpRatToInt64(microExact),
		PriceLines:          b,
	}
}

func decimalProduct(values ...*big.Rat) *big.Rat {
	product := new(big.Rat).SetInt64(1)
	for _, value := range values {
		if value == nil {
			return new(big.Rat)
		}
		product.Mul(product, value)
	}
	return product
}

func addDecimalTokenCost(total *big.Rat, tokens int, price float64) {
	if total == nil || tokens <= 0 || price <= 0 {
		return
	}
	total.Add(total, decimalProduct(
		new(big.Rat).SetInt64(int64(tokens)),
		domain.DecimalRat(price),
	))
}

func standardTariff(tiers []domain.TokenPriceTier) []domain.TokenPriceTier {
	out := append([]domain.TokenPriceTier(nil), tiers...)
	for i := range out {
		out[i].UltraFast = nil
	}
	return out
}

func reconcileServiceTier(requested domain.ServiceTier, reported string) domain.ServiceTierReceipt {
	if requested == "" {
		requested = domain.ServiceTierStandard
	}
	r := domain.ServiceTierReceipt{Requested: requested, Reported: reported, Settled: requested}
	switch reported {
	case "":
		r.Basis = "unreported"
		return r
	case "ultrafast":
		r.Settled = domain.ServiceTierUltraFast
	case "priority", "fast":
		r.Settled = domain.ServiceTierFast
	case "standard", "default", "flex":
		r.Settled = domain.ServiceTierStandard
	default:
		r.Basis = "unrecognized"
		return r
	}
	if r.Settled != requested && (r.Settled == domain.ServiceTierUltraFast || requested == domain.ServiceTierStandard) {
		r.Settled = requested
		r.Basis = "capped_at_request"
	} else {
		r.Basis = "upstream"
	}
	return r
}

func billingServiceTier(req *serving.Request) domain.ServiceTier {
	if req != nil && req.ServiceTier != "" {
		return req.ServiceTier
	}
	return domain.ServiceTierStandard
}

func marshalBillingBreakdown(
	result domain.BillingResult,
	accountBase, tenantCharge billingCostLine,
	userRetail *billingCostLine,
) []byte {
	priceLines := accountBase.PriceLines
	if userRetail != nil {
		priceLines = userRetail.PriceLines
	}
	raw, err := json.Marshal(billingBreakdownSnapshot{
		// Version 5 drops the platform-payable line: platform cost is no longer
		// tracked in this system. Replay tooling keys off this.
		Version:     5,
		TierReceipt: result.TierReceipt, ServiceTier: result.ServiceTier,
		CatalogBase:      accountBase,
		TenantPayable:    tenantCharge,
		UserPayable:      userRetail,
		UserChargedMicro: result.UserChargedMicro,
		PriceLines:       priceLines,
	})
	if err != nil {
		return nil
	}
	return raw
}

// billableUnits reports the headline quantity + unit for the usage row.
func billableUnits(u domain.TokenUsage) (int64, string) {
	if u.ImageCount > 0 {
		return int64(u.ImageCount), "image"
	}
	if u.VideoSeconds > 0 {
		return int64(u.VideoSeconds), "second"
	}
	return int64(u.TotalTokens()), "token"
}

func billableUnitsForCapability(u domain.TokenUsage, capability domain.CapabilityType) (int64, string) {
	switch capability {
	case domain.CapabilityImage:
		return int64(u.ImageCount), "image"
	case domain.CapabilityVideo:
		return int64(u.VideoSeconds), "second"
	default:
		return billableUnits(u)
	}
}

func settlementUsage(req *serving.Request) domain.TokenUsage {
	serving.ApplyReportedUsage(req)
	usage := req.TokenUsage
	// Provider usage payloads occasionally report overlapping cache counters.
	// Keep one deterministic snapshot for billing and usage records: cache-read
	// wins, cache-write consumes the remaining prompt tokens, and negatives are
	// treated as absent. The raw priceBreakdown helper remains strict for config
	// validation; runtime settlement is the normalization boundary.
	if usage.PromptTokens < 0 {
		usage.PromptTokens = 0
	}
	if usage.CacheReadTokens < 0 {
		usage.CacheReadTokens = 0
	}
	if usage.CacheWriteTokens < 0 {
		usage.CacheWriteTokens = 0
	}
	if usage.CacheReadTokens > usage.PromptTokens {
		usage.CacheReadTokens = usage.PromptTokens
	}
	remaining := usage.PromptTokens - usage.CacheReadTokens
	if usage.CacheWriteTokens > remaining {
		usage.CacheWriteTokens = remaining
	}
	if usage.CacheWrite1hTokens < 0 || usage.CacheWrite1hTokens > usage.CacheWriteTokens {
		usage.CacheWrite1hTokens = 0
	}
	if req.MediaUsageConfirmed {
		req.TokenUsage = usage
		return usage
	}
	switch req.CapabilityType {
	case domain.CapabilityImage:
		usage.ImageCount = 0
	case domain.CapabilityVideo:
		usage.VideoSeconds = 0
	}
	req.TokenUsage = usage
	return usage
}

// lookupImageUSD classifies OpenAI Image 2 sizes into fixed price tiers.
// Unrecognised sizes use the explicit default price.
func lookupImageUSD(prices []domain.ResolutionUSDPrice, defaultPrice float64, size string) float64 {
	tier, ok := corebilling.ClassifyOpenAIImagePriceTier(size)
	if !ok {
		return defaultPrice
	}
	return lookupResolutionUSD(prices, defaultPrice, tier)
}

// lookupResolutionUSD returns the exact price when present; otherwise it falls
// back to the explicit default price. Video pricing continues to use literal
// resolution matching.
func lookupResolutionUSD(prices []domain.ResolutionUSDPrice, defaultPrice float64, resolution string) float64 {
	if resolution != "" {
		for _, p := range prices {
			if p.Resolution == resolution {
				return p.Price
			}
		}
	}
	return defaultPrice
}

// estimateRouteCost compares candidates using one consistent synthetic usage.
// Actual charging still uses provider-reported usage and the immutable snapshot.
func estimateRouteCost(req *serving.Request, cand *domain.RouteCandidate, snapshot domain.BillingSnapshot) int64 {
	usage := routeEstimateUsage(req, cand.CapabilityType)
	breakdown, err := priceBreakdownForCapability(usage, snapshot.AccountEntry, cand.CapabilityType)
	if err != nil {
		return math.MaxInt64
	}
	return costLineFromBreakdown(breakdown, cand.TenantMultiplier).CostMicro
}

// The gateway has already decoded JSON and multipart media metadata. Never
// mutate those counters or promote this estimate to evidence for settlement.
func routeEstimateUsage(req *serving.Request, capability domain.CapabilityType) domain.TokenUsage {
	var body []byte
	if req.Envelope != nil {
		body = req.Envelope.ClientBody
	}
	switch capability {
	case domain.CapabilityImage:
		n, size := req.TokenUsage.ImageCount, req.TokenUsage.ImageResolution
		if n == 0 && size == "" {
			// Internal callers may provide only an OpenAI JSON envelope.
			var in struct {
				N    int    `json:"n"`
				Size string `json:"size"`
			}
			if json.Unmarshal(body, &in) == nil {
				n, size = in.N, in.Size
			}
		}
		if n < 1 || n > domain.MaxImageOutputCount {
			n = domain.DefaultImageOutputCount
		}
		return domain.TokenUsage{ImageCount: n, ImageResolution: size}
	case domain.CapabilityVideo:
		seconds := req.TokenUsage.VideoSeconds
		if seconds <= 0 {
			seconds = 1 // Compare unit rates if no duration was supplied.
		}
		return domain.TokenUsage{VideoSeconds: seconds, VideoResolution: req.TokenUsage.VideoResolution}
	}

	usage := domain.TokenUsage{PromptTokens: (len(body) + 2) / 3}
	if capability == domain.CapabilityEmbedding || capability == domain.CapabilityRerank {
		return usage
	}
	var in struct {
		MaxTokens           int `json:"max_tokens"`
		MaxOutputTokens     int `json:"max_output_tokens"`
		MaxCompletionTokens int `json:"max_completion_tokens"`
	}
	_ = json.Unmarshal(body, &in)
	for _, limit := range []int{in.MaxCompletionTokens, in.MaxOutputTokens, in.MaxTokens, 1024} {
		if limit > 0 {
			usage.CompletionTokens = limit
			break
		}
	}
	return usage
}
