package postgres

import (
	"context"

	dbgen "xiaodou/dai/internal/ai/db/gen"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/serving"
)

type priceLookup struct{ book, model, capability string }
type pricingReads struct {
	price func(context.Context, priceLookup) (domain.PriceBookEntry, error)
	group func(context.Context, dbgen.GetUserGroupParams) (dbgen.AiUserGroup, error)
}

// BillingGuardStep walks candidates serially. Share just the underlying reads
// for this walk; every candidate still gets its own tier, multipliers and cost.
func (r pricingReads) ForRequest() serving.BillingSnapshotResolver {
	return pricingReads{price: oncePerPricingKey(r.price), group: oncePerPricingKey(r.group)}
}
func oncePerPricingKey[K comparable, V any](load func(context.Context, K) (V, error)) func(context.Context, K) (V, error) {
	type result struct {
		v   V
		err error
	}
	reads := make(map[K]result)
	return func(ctx context.Context, k K) (V, error) {
		if r, ok := reads[k]; ok {
			return r.v, r.err
		}
		v, err := load(ctx, k)
		reads[k] = result{v, err}
		return v, err
	}
}
