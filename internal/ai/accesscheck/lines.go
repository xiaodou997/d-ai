package accesscheck

import (
	"context"
	"errors"
	"time"

	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/routing"
)

// The checker can only observe. In particular it must never reserve a slot,
// rotate a pool, trigger catalog discovery or touch credential last-use time.
type Lines struct {
	Availability interface {
		Read(context.Context, []routing.FaultScope) (map[string]routing.AvailabilitySnapshot, error)
	}
	Capacity interface {
		Available(context.Context, string, int) (bool, error)
	}
	Pool interface {
		ListModelCredentials(context.Context, string) ([]domain.CredentialModelIdentity, error)
		ReadCredentialQuotas(context.Context, []string) (map[string][]domain.CredentialQuota, error)
	}
	Catalog interface {
		CachedCredentialModels(domain.CredentialModelIdentity) domain.CredentialModelCatalog
	}
}

var errUnknown = errors.New("availability not confirmed")

func (s *Lines) Inspect(ctx context.Context, candidates []*domain.RouteCandidate) (bool, error) {
	pools := map[string][]domain.CredentialModelIdentity{}
	var ids []string
	uncertain := false
	for _, c := range candidates {
		if !c.IsPoolRoute() {
			continue
		}
		if _, ok := pools[c.PoolID]; ok {
			continue
		}
		refs, err := s.Pool.ListModelCredentials(ctx, c.PoolID)
		if err != nil {
			uncertain = true
			refs = nil
		}
		pools[c.PoolID] = refs
		for _, ref := range refs {
			ids = append(ids, ref.ID)
		}
	}
	var quotas map[string][]domain.CredentialQuota
	if len(ids) > 0 {
		var err error
		quotas, err = s.Pool.ReadCredentialQuotas(ctx, ids)
		if err != nil {
			uncertain = true
			pools = nil
		}
	}
	now := time.Now()
	var paths [][]routing.FaultScope
	for _, c := range candidates {
		if limit := c.UpstreamConcurrencyLimit; limit != nil && *limit > 0 {
			ok, err := s.Capacity.Available(ctx, c.EffectiveAccountID(), *limit)
			if err != nil {
				uncertain = true
				continue
			}
			if !ok {
				continue
			}
		}
		if !c.IsPoolRoute() {
			paths = append(paths, routing.CandidateScopes(c, nil))
			continue
		}
		for _, ref := range pools[c.PoolID] {
			if s.Catalog.CachedCredentialModels(ref).Excludes(c.EffectiveUpstreamModel(), now.UnixMilli()) {
				continue
			}
			blocked := false
			for _, q := range quotas[ref.ID] {
				if (q.Model == "" || q.Model == c.EffectiveUpstreamModel()) && q.BlockedUntil(now.UnixMilli()) > 0 {
					blocked = true
					break
				}
			}
			if !blocked {
				paths = append(paths, routing.CandidateScopes(c, &domain.OAuthCredential{ID: ref.ID}))
			}
		}
	}
	for len(paths) > 0 {
		batch := paths[:min(16, len(paths))]
		paths = paths[len(batch):]
		var scopes []routing.FaultScope
		for _, path := range batch {
			scopes = append(scopes, path...)
		}
		states, err := s.Availability.Read(ctx, scopes)
		if err != nil {
			return false, err
		}
		for _, path := range batch {
			ready := true
			for _, scope := range path {
				state, ok := states[scope.Key]
				if !ok || state.Phase == routing.Recovering {
					uncertain = true
					ready = false
				}
				if state.Phase != routing.Available || state.Busy {
					ready = false
				}
			}
			if ready {
				return true, nil
			}
		}
	}
	if uncertain {
		return false, errUnknown
	}
	return false, nil
}
