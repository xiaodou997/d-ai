package serving

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/routing"
)

type batchAvailability struct {
	recordingHealth
	sizes  []int
	failOn int
}

func (r *batchAvailability) Read(_ context.Context, scopes []routing.FaultScope) (map[string]routing.AvailabilitySnapshot, error) {
	r.sizes = append(r.sizes, len(scopes))
	if r.failOn == len(r.sizes) {
		return nil, routing.ErrAvailabilityUnavailable
	}
	m := map[string]routing.AvailabilitySnapshot{}
	for _, s := range scopes {
		phase := routing.Available
		if s.EndpointID == "endpoint-2" {
			phase = routing.Cooling
		}
		if s.EndpointID == "endpoint-17" {
			phase = routing.Recovering
		}
		m[s.Key] = routing.AvailabilitySnapshot{Scope: s, Phase: phase, RetryAt: 123}
	}
	return m, nil
}
func TestBatchAvailabilityKeepsScopeAndOrder(t *testing.T) {
	var cs []*domain.RouteCandidate
	for i := 0; i < 33; i++ {
		c := runtimeCandidate(fmt.Sprintf("endpoint-%d", i))
		c.CandidateID = fmt.Sprint(i)
		cs = append(cs, c)
	}
	r := &batchAvailability{}
	s := &ExecuteStep{Availability: r}
	req := &Request{Candidates: cs, UsedCandidates: map[string]bool{}}
	got, recovery, err := s.prepareEligible(t.Context(), req)
	if err != nil || len(got) != 32 || len(r.sizes) != 3 || req.AvailabilityRetryAt != 123 || !req.UsedCandidates[cs[2].Key()] || !recovery[cs[17].Key()] {
		t.Fatalf("eligible=%d reads=%v retry=%d err=%v", len(got), r.sizes, req.AvailabilityRetryAt, err)
	}
	// All routes share their account authentication scope; each endpoint
	// also has three distinct scopes. No batch should repeat the common key.
	if r.sizes[0] != 49 || r.sizes[1] != 49 || r.sizes[2] != 4 {
		t.Fatal(r.sizes)
	}
	for i, c := range got {
		j := i
		if i >= 2 {
			j++
		}
		if c != cs[j] || recovery[c.Key()] != (j == 17) {
			t.Fatal(i, c.Key())
		}
	}
	r.sizes = nil
	r.failOn = 2
	if got, _, err := s.prepareEligible(t.Context(), &Request{Candidates: cs, UsedCandidates: map[string]bool{}}); !errors.Is(err, routing.ErrAvailabilityUnavailable) || got != nil {
		t.Fatal(got, err)
	}
}
