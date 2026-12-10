package serving

import (
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/routing"
)

func BenchmarkDirectAvailability(b *testing.B) {
	addr := os.Getenv("DAI_TEST_REDIS_ADDR")
	if addr == "" {
		b.Skip("set DAI_TEST_REDIS_ADDR to a test Redis instance")
	}
	client := redis.NewClient(&redis.Options{Addr: addr})
	b.Cleanup(func() { _ = client.Close() })
	step := ExecuteStep{Availability: routing.NewRedisAvailability(client)}
	for _, n := range []int{1, 32, 128} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			cs := make([]*domain.RouteCandidate, n)
			for i := range cs {
				id := uuid.NewString()
				cs[i] = &domain.RouteCandidate{CandidateID: id, AccountID: id, EndpointID: id, ModelCode: "bench"}
			}
			for b.Loop() {
				req := Request{Candidates: cs, UsedCandidates: map[string]bool{}}
				out, _, err := step.prepareEligible(b.Context(), &req)
				if err != nil || len(out) != n {
					b.Fatalf("got %d routes, err=%v", len(out), err)
				}
			}
		})
	}
}
