package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"sort"

	"xiaodou/dai/internal/ai/commercial"
	"xiaodou/dai/internal/ai/core/identity"
	"xiaodou/dai/internal/ai/core/surface"
	"xiaodou/dai/internal/ai/domain"
)

type codexPoolCatalog interface {
	CodexPoolLimits(context.Context, string) (domain.CodexPoolSnapshot, error)
}

type CodexCatalog struct {
	groups *GroupAccessReader
	routes *RouteInspector
	repo   *CommercialRepo
	pools  codexPoolCatalog
}

func NewCodexCatalog(groups *GroupAccessReader, routes *RouteInspector, repo *CommercialRepo, pools codexPoolCatalog) *CodexCatalog {
	return &CodexCatalog{groups: groups, routes: routes, repo: repo, pools: pools}
}

func (c *CodexCatalog) ListCodexModels(ctx context.Context, subject identity.Subject) ([]domain.CodexCatalogEntry, error) {
	group := subject.GroupID
	if group == "" {
		return nil, nil
	}
	ids, err := c.groups.AccessibleGroupIDsForSubject(ctx, &subject)
	if err != nil || len(ids) != 1 || ids[0] != group {
		return nil, err
	}
	data, err := c.repo.LoadDispatchData(ctx, subject.TenantID, ids)
	if err != nil {
		return nil, err
	}
	rows, err := c.routes.groupModelRoutes(ctx, nil, domain.CapabilityChat, ids)
	if err != nil {
		return nil, err
	}
	byModel := make(map[string]domain.CodexModelLimits)
	pools := make(map[string]domain.CodexPoolSnapshot)
	for _, r := range rows {
		accept, bridge := commercial.ResolveGroupClientSurfacePolicy(data.ClientSurfaces[group], surface.OpenAIResponses, r.GroupAllowConversion)
		if !accept {
			continue
		}
		if _, _, ok := chooseProviderProtocolWithSupport(c.routes.bridgeSupport, domain.CapabilityChat, domain.ProtocolOpenAIResponses, candidateSupportedProtocols(r), bridge, true); !ok {
			continue
		}
		var limits domain.CodexModelLimits
		if r.PoolID != nil {
			if c.pools == nil {
				return nil, errors.New("pool model catalog is unavailable")
			}
			cards, ok := pools[*r.PoolID]
			if !ok {
				cards, err = c.pools.CodexPoolLimits(ctx, *r.PoolID)
				if err != nil {
					return nil, err
				}
				pools[*r.PoolID] = cards
			}
			limits, ok = cards.Models[r.UpstreamModel]
			if !ok && cards.Complete {
				continue
			}
		}
		var cfg struct {
			Codex domain.CodexBindingPolicy `json:"codex"`
		}
		if len(r.ConfigJSON) > 0 && json.Unmarshal(r.ConfigJSON, &cfg) == nil {
			limits = cfg.Codex.Apply(limits)
		}
		limits.UltraFast = limits.UltraFast && r.UltraFastPriced && r.FixedProviderType != nil && *r.FixedProviderType == string(domain.FixedProviderCodex)
		if prev, ok := byModel[r.ModelCode]; ok {
			limits = prev.Intersect(limits)
		}
		byModel[r.ModelCode] = limits
	}
	models := make([]string, 0, len(byModel))
	for id := range byModel {
		models = append(models, id)
	}
	names := data.CatalogModelNames(group, surface.OpenAIResponses, models, subject.AllowedModels)
	out := make([]domain.CodexCatalogEntry, 0, len(names))
	for name, target := range names {
		out = append(out, domain.CodexCatalogEntry{Slug: name, Limits: byModel[target]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, nil
}
