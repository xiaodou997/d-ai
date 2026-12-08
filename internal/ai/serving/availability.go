package serving

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/routing"
)

type ExcludingCredentialSelector interface {
	SelectCredentialExcluding(context.Context, string, string, []string) (*domain.OAuthCredential, error)
}

func candidateScopes(c *domain.RouteCandidate, cred *domain.OAuthCredential) []routing.FaultScope {
	return routing.CandidateScopes(c, cred)
}

type CredentialCandidateLister interface {
	ListCredentialCandidates(context.Context, string) ([]string, int64, error)
}

type CredentialModelReader interface {
	ReadCredentialModels(context.Context, string) (map[string]domain.CredentialModelCatalog, error)
}

// Expand credential identities without decrypting secrets or occupying leases.
// Their pricing remains the immutable group/pool snapshot prepared earlier.
func (s *ExecuteStep) expandCredentialCandidates(ctx context.Context, req *Request) error {
	lister, ok := s.OAuthPool.(CredentialCandidateLister)
	if !ok {
		return nil
	}
	out := []*domain.RouteCandidate{}
	byPool := map[string][]string{}
	for _, c := range req.Candidates {
		if !c.IsPoolRoute() || c.CredentialID != "" {
			out = append(out, c)
			continue
		}
		ids, loaded := byPool[c.PoolID]
		if !loaded {
			var at int64
			var err error
			ids, at, err = lister.ListCredentialCandidates(ctx, c.PoolID)
			if err != nil {
				return err
			}
			byPool[c.PoolID] = ids
			if at > 0 && (req.AvailabilityRetryAt == 0 || at < req.AvailabilityRetryAt) {
				req.AvailabilityRetryAt = at
			}
		}
		if len(ids) == 0 {
			req.recordSkippedCandidate(c, "no_credential")
		}
		for _, id := range ids {
			clone := *c
			clone.CredentialID = id
			clone.CandidateID = domain.CandidateIdentity(c.Key(), id, c.EffectiveUpstreamModel(), c.OperationKey())
			out = append(out, &clone)
			if req.BillingSnapshots != nil {
				if snapshot, exists := req.BillingSnapshots[c.Key()]; exists {
					req.BillingSnapshots[clone.Key()] = snapshot
				}
			}
		}
	}
	req.Candidates = out
	return nil
}

func credentialUseKey(c *domain.RouteCandidate, id string) string {
	return id + "\x00" + c.EffectiveUpstreamModel() + "\x00" + c.OperationKey()
}
func credentialUsed(req *Request, c *domain.RouteCandidate, id string) bool {
	return req.UsedCredentials[id] || req.UsedCredentials[credentialUseKey(c, id)]
}

func scopeOfKind(scopes []routing.FaultScope, kind string) string {
	for _, scope := range scopes {
		if scope.Kind == kind {
			return scope.Key
		}
	}
	return ""
}

// Each candidate only observes its own scopes, even when the read also
// contains state for other accounts. Acquire remains authoritative at send.
func candidateAvailability(req *Request, scopes []routing.FaultScope, states map[string]routing.AvailabilitySnapshot) (bool, bool) {
	recovering := false
	var blockedUntil int64
	for _, scope := range scopes {
		state := states[scope.Key]
		if state.Phase == routing.Cooling || state.Busy {
			at := state.RetryAt
			if state.Busy {
				at = state.LeaseUntil
			}
			blockedUntil = max(blockedUntil, at)
		}
		if state.Phase == routing.Recovering {
			recovering = true
		}
	}
	if blockedUntil > 0 {
		if req.AvailabilityRetryAt == 0 || blockedUntil < req.AvailabilityRetryAt {
			req.AvailabilityRetryAt = blockedUntil
		}
		return false, false
	}

	return true, recovering
}

// prepareEligible separates physical availability from tenant preference. It
// never claims a recovery slot and never calls a model endpoint.
func (s *ExecuteStep) prepareEligible(ctx context.Context, req *Request) ([]*domain.RouteCandidate, map[string]bool, error) {
	eligible := make([]*domain.RouteCandidate, 0, len(req.Candidates))
	models := map[string]map[string]domain.CredentialModelCatalog{}
	if s.CredentialModels != nil {
		for _, c := range req.Candidates {
			if c == nil || !c.IsPoolRoute() || req.UsedCandidates[c.Key()] {
				continue
			}
			if _, read := models[c.PoolID]; !read {
				// Discovery is advisory. A failed read must not turn an unknown
				// account capability into an unavailable gateway.
				catalog, err := s.CredentialModels.ReadCredentialModels(ctx, c.PoolID)
				if err != nil {
					zap.L().Warn("account model capabilities unavailable", zap.String("pool_id", c.PoolID), zap.Error(err))
				}
				models[c.PoolID] = catalog
			}
		}
	}
	quotas := map[string][]domain.CredentialQuota{}
	if reader, ok := s.OAuthPool.(interface {
		ReadCredentialQuotas(context.Context, []string) (map[string][]domain.CredentialQuota, error)
	}); ok {
		ids := []string{}
		seen := map[string]bool{}
		for _, c := range req.Candidates {
			if c.CredentialID != "" && !seen[c.CredentialID] {
				ids = append(ids, c.CredentialID)
				seen[c.CredentialID] = true
			}
		}
		var err error
		quotas, err = reader.ReadCredentialQuotas(ctx, ids)
		if err != nil {
			return nil, nil, err
		}
	}
	recovery := map[string]bool{}
	if req.PreparedCredentials == nil {
		req.PreparedCredentials = map[string]*domain.OAuthCredential{}
	}
	if req.UsedCredentials == nil {
		req.UsedCredentials = map[string]bool{}
	}
	for i := 0; i < len(req.Candidates); i++ {
		c := req.Candidates[i]
		if c == nil || req.UsedCandidates[c.Key()] {
			continue
		}
		if capacity, ok := s.UpstreamLimiter.(interface {
			Available(context.Context, string, int) (bool, error)
		}); ok && c.UpstreamConcurrencyLimit != nil {
			ready, err := capacity.Available(ctx, c.EffectiveAccountID(), *c.UpstreamConcurrencyLimit)
			if err != nil {
				return nil, nil, err
			}
			if !ready {
				req.recordSkippedCandidate(c, "upstream_capacity_exhausted")
				req.UsedCandidates[c.Key()] = true
				continue
			}
		}
		var cred *domain.OAuthCredential
		if c.CredentialID != "" {
			if credentialUsed(req, c, c.CredentialID) {
				continue
			}
			cred = &domain.OAuthCredential{ID: c.CredentialID}
		} else if c.IsPoolRoute() && s.OAuthPool != nil {
			cred = req.PreparedCredentials[c.Key()]
			if cred != nil && credentialUsed(req, c, cred.ID) {
				cred = nil
			}
			excluded := []string{}
			suffix := "\x00" + c.EffectiveUpstreamModel() + "\x00" + c.OperationKey()
			for id := range req.UsedCredentials {
				if !strings.Contains(id, "\x00") {
					excluded = append(excluded, id)
				} else if strings.HasSuffix(id, suffix) {
					excluded = append(excluded, strings.TrimSuffix(id, suffix))
				}
			}
			if cred == nil {
				var err error
				if picker, ok := s.OAuthPool.(ExcludingCredentialSelector); ok {
					cred, err = picker.SelectCredentialExcluding(ctx, c.PoolID, c.OAuthStrategy, excluded)
				} else {
					cred, err = s.selectPoolCredential(ctx, req, c)
				}
				if err != nil {
					cred = nil
				}
			}
			if cred == nil {
				req.recordSkippedCandidate(c, "no_credential")
				req.UsedCandidates[c.Key()] = true
				continue
			}
			req.PreparedCredentials[c.Key()] = cred
		}
		if cred != nil {
			if models[c.PoolID][cred.ID].Excludes(c.EffectiveUpstreamModel(), time.Now().UnixMilli()) {
				req.recordSkippedCandidate(c, "credential_model_unsupported")
				req.UsedCandidates[c.Key()] = true
				continue
			}
			var until int64
			for _, q := range quotas[cred.ID] {
				if q.Model == "" || q.Model == c.EffectiveUpstreamModel() {
					until = max(until, q.BlockedUntil(time.Now().UnixMilli()))
				}
			}
			if until > 0 {
				req.recordSkippedCandidate(c, "quota_exhausted")
				req.UsedCandidates[c.Key()] = true
				if req.AvailabilityRetryAt == 0 || until < req.AvailabilityRetryAt {
					req.AvailabilityRetryAt = until
				}
				continue
			}
		}

		if s.Availability == nil {
			eligible = append(eligible, c)
			recovery[c.Key()] = false
			continue
		}

		byCandidate, states, err := s.readAvailabilityBatch(ctx, req, i, cred)
		if err != nil {
			return nil, nil, err
		}
		batch := req.Candidates[i : i+len(byCandidate)]
		for j, route := range batch {
			if req.UsedCandidates[route.Key()] {
				continue
			}
			ok, trial := candidateAvailability(req, byCandidate[j], states)
			if !ok {
				req.recordSkippedCandidate(route, "cooling")
				req.UsedCandidates[route.Key()] = true
				continue
			}
			eligible = append(eligible, route)
			recovery[route.Key()] = trial
		}
		i += len(batch) - 1
	}
	return eligible, recovery, nil
}

func (s *ExecuteStep) readAvailabilityBatch(ctx context.Context, req *Request, i int, cred *domain.OAuthCredential) ([][]routing.FaultScope, map[string]routing.AvailabilitySnapshot, error) {
	// Only look ahead past candidates with no capacity, credential or
	// quota selection work. Preserve the order and side effects of those
	// checks and bound the time spent by a single Redis Lua invocation.
	end := i + 1
	for end < len(req.Candidates) && end-i < 16 {
		next := req.Candidates[end]
		if next == nil || next.IsPoolRoute() || next.CredentialID != "" || next.UpstreamConcurrencyLimit != nil || req.UsedCandidates[next.Key()] {
			break
		}
		end++
	}
	batch := req.Candidates[i:end]
	byCandidate := make([][]routing.FaultScope, len(batch))
	byCandidate[0] = candidateScopes(batch[0], cred)
	scopes := byCandidate[0]
	if len(batch) > 1 {
		scopes = make([]routing.FaultScope, 0, 4*len(batch))
		seen := make(map[string]bool, 4*len(batch))
		for j, route := range batch {
			if j > 0 {
				byCandidate[j] = candidateScopes(route, nil)
			}
			for _, scope := range byCandidate[j] {
				if !seen[scope.Key] {
					scopes = append(scopes, scope)
					seen[scope.Key] = true
				}
			}
		}
	}
	states, err := s.Availability.Read(ctx, scopes)
	if err != nil {
		return nil, nil, err
	}
	return byCandidate, states, nil
}

func (s *ExecuteStep) acquireAvailability(ctx context.Context, req *Request, c *domain.RouteCandidate) error {
	req.AvailabilityPermit = nil
	req.AvailabilityResult = routing.AvailabilityOutcome{}
	if s.Availability == nil {
		return nil
	}
	p, err := s.Availability.Acquire(ctx, candidateScopes(c, req.SelectedCredential), candidateProbeLease(c))
	if err != nil {
		var denied *routing.AdmissionDenied
		if errors.As(err, &denied) && (req.AvailabilityRetryAt == 0 || denied.RetryAt < req.AvailabilityRetryAt) {
			req.AvailabilityRetryAt = denied.RetryAt
		}
		return err
	}
	req.AvailabilityPermit = p
	return nil
}

func (s *ExecuteStep) finishAvailability(req *Request) {
	if s.Availability == nil || req.AvailabilityPermit == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	states, err := s.Availability.Complete(ctx, req.AvailabilityPermit, req.AvailabilityResult)
	if err != nil {
		zap.L().Error("availability completion failed", requestLogFields(req, zap.Error(err))...)
	}
	if len(req.Attempts) > 0 {
		a := &req.Attempts[len(req.Attempts)-1]
		for _, state := range states {
			if state.Phase == routing.Cooling && state.Epoch > req.AvailabilityPermit.Epochs[state.Scope.Key] {
				a.CooldownEntered = true
				a.RetryAt = state.RetryAt
			}
		}
	}
	req.AvailabilityPermit = nil
}

func availabilityVerdict(req *Request, c *domain.RouteCandidate, out Outcome) routing.AvailabilityOutcome {
	scopes := candidateScopes(c, req.SelectedCredential)
	v := routing.AvailabilityOutcome{Success: out.Status == ResultSuccess, CooldownUntil: out.RetryAt}
	switch out.Status {
	case ResultNetwork:
		v.FailureScope = scopeOfKind(scopes, "transport")
		v.HealthFailure = true
	case ResultServerError, ResultTimeout:
		v.FailureScope = scopeOfKind(scopes, "model")
		v.HealthFailure = true
		var dns *net.DNSError
		var op *net.OpError
		if errors.As(out.Err, &dns) || errors.As(out.Err, &op) && op.Op == "dial" {
			v.FailureScope = scopeOfKind(scopes, "transport")
		}
	case ResultUnauthorized:
		v.FailureScope = scopeOfKind(scopes, "authentication")
		v.Authentication = true
	case ResultRateLimited, ResultQuotaExhausted:
		v.FailureScope = scopeOfKind(scopes, "rate_limit")
		v.CooldownUntil = out.RetryAt
	case ResultModelError:
		v.FailureScope = scopeOfKind(scopes, "model")
	}
	v.Reason = out.Status.String()
	return v
}

func retryAfter(headers http.Header) int64 {
	v := strings.TrimSpace(headers.Get("Retry-After"))
	if n, err := strconv.ParseInt(v, 10, 32); err == nil && n >= 0 {
		return time.Now().Add(time.Duration(n) * time.Second).UnixMilli()
	}
	if t, err := http.ParseTime(v); err == nil && t.After(time.Now()) {
		return t.UnixMilli()
	}
	return 0
}

func setAvailabilityRetryAfter(req *Request) {
	if req.Envelope == nil || req.Envelope.W == nil || req.AvailabilityRetryAt <= 0 {
		return
	}
	seconds := (req.AvailabilityRetryAt - time.Now().UnixMilli() + 999) / 1000
	if seconds < 1 {
		seconds = 1
	}
	req.Envelope.W.Header().Set("Retry-After", fmt.Sprint(seconds))
}

type AttemptRecorder interface {
	RecordAttempt(context.Context, *Request, int) error
}

func (s *ExecuteStep) recordCompletedAttempt(ctx context.Context, req *Request, c *domain.RouteCandidate, index int) {
	a := &req.Attempts[index]
	a.OutcomeFinal = true
	if a.Outcome == ResultSuccess && req.RequestStatus != domain.RequestSuccess {
		a.Outcome = ResultRejected
		a.AvailabilityOutcome = a.Outcome.String()
	}
	if (req.ClientDeliveryState == domain.ClientDeliveryDisconnected || req.ClientDeliveryState == domain.ClientDeliveryWriteFailed) && a.Outcome == ResultSuccess {
		a.Outcome = ResultCanceled
		a.AvailabilityOutcome = ResultCanceled.String()
	}
	if a.AvailabilityOutcome == "" {
		a.AvailabilityOutcome = a.Outcome.String()
	}
	success := a.Outcome == ResultSuccess && req.RequestStatus == domain.RequestSuccess
	failure := a.Outcome == ResultNetwork || a.Outcome == ResultTimeout || a.Outcome == ResultServerError || a.Outcome == ResultUnauthorized || a.Outcome == ResultRateLimited || a.Outcome == ResultQuotaExhausted || a.Outcome == ResultCapacityExhausted || a.Outcome == ResultModelError
	if stats, ok := s.Stats.(routing.OutcomeStats); ok {
		stats.Observe(context.WithoutCancel(ctx), candidateStatsKey(c, req.IsStream), success, failure, a.FirstOutputMs, a.TotalMs)
		if c.IsPoolRoute() && c.CredentialID != "" {
			stats.Observe(context.WithoutCancel(ctx), candidateStatsKey(poolTarget(c), req.IsStream), success, failure, a.FirstOutputMs, a.TotalMs)
		}
	}
	if recorder, ok := s.CompletionRecorder.(AttemptRecorder); ok {
		recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		if err := recorder.RecordAttempt(recordCtx, req, index); err != nil {
			zap.L().Error("upstream attempt record failed; request seal will retry", requestLogFields(req, zap.Error(err))...)
		}
	}
}
