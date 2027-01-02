package postgres

import (
	"context"
	"testing"
	coreidentity "xiaodou/dai/internal/ai/core/identity"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/serving"
)

func TestRouteEstimateUsesOnlyTheRoutedUnit(t *testing.T) {
	// The very same fields are legitimate in text requests (e.g. number of choices).
	// Neither a count nor a resolution turns those requests into image generation.
	const body = `{"n":2,"size":"2048x2048","max_tokens":5,"max_output_tokens":10,"max_completion_tokens":20}`
	prompt := int64((len(body) + 2) / 3)
	for _, tt := range []struct {
		cap    domain.CapabilityType
		output int64
	}{{domain.CapabilityChat, 20}, {domain.CapabilityEmbedding, 0}, {domain.CapabilityRerank, 0}} {
		t.Run(string(tt.cap), func(t *testing.T) {
			reads := pricingReads{price: func(_ context.Context, key priceLookup) (domain.PriceBookEntry, error) {
				factor := 1.0
				if key.book == "expensive" {
					factor = 10
				}
				return domain.PriceBookEntry{PriceBookID: key.book, CapabilityType: key.capability, ModelCode: key.model,
					TokenPriceTiers: []domain.TokenPriceTier{{InputPerToken: .000003 * factor, OutputPerToken: .000006 * factor}}}, nil
			}}
			a := &domain.RouteCandidate{CandidateID: "a", RouteID: "ra", ModelCode: "m", AccountPriceBookID: "cheap", RetailPriceBookID: "retail", RoutePolicy: "cost", TenantMultiplier: 1, GroupDefaultUserMultiplier: 1, CapabilityType: tt.cap}
			b := *a
			b.CandidateID = "b"
			b.RouteID = "rb"
			b.AccountPriceBookID = "expensive"
			req := &serving.Request{Subject: &coreidentity.Subject{TenantID: "t", Scope: coreidentity.ScopeTenant}, Envelope: &serving.RequestEnvelope{ClientBody: []byte(body)}, CapabilityType: tt.cap, Candidates: []*domain.RouteCandidate{&b, a}}
			if err := (&serving.BillingGuardStep{Resolver: reads}).Execute(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			if want := 3*prompt + 6*tt.output; a.EstimatedCostMicro != want || b.EstimatedCostMicro != 10*want {
				t.Fatalf("estimates = %d/%d, want %d/%d", a.EstimatedCostMicro, b.EstimatedCostMicro, want, 10*want)
			}
			if got := (&serving.MultiDimScorer{}).Pick(t.Context(), serving.RouteScoringContext{}, req.Candidates, nil); got != a {
				t.Fatal("higher cost won")
			}
			if req.TokenUsage != (domain.TokenUsage{}) || req.MediaUsageConfirmed {
				t.Fatal("estimate leaked into usage")
			}
		})
	}
}

func TestRouteEstimateUsesNormalizedMediaMetadataWithoutChargingIt(t *testing.T) {
	snapshot := domain.BillingSnapshot{AccountEntry: domain.PriceBookEntry{
		ImageDefaultPrice: 0.02, ImagePrices: []domain.ResolutionUSDPrice{{Resolution: "2k", Price: 0.03}},
		VideoDefaultPrice: 0.05, VideoPrices: []domain.ResolutionUSDPrice{{Resolution: "720p", Price: 0.012}}}}
	for _, tt := range []struct {
		name  string
		cap   domain.CapabilityType
		body  string
		usage domain.TokenUsage
		want  int64
	}{
		{"multipart", domain.CapabilityImage, "--not-json", domain.TokenUsage{ImageCount: 2, ImageResolution: "2048x2048"}, 60000},
		{"gateway_wins", domain.CapabilityImage, `{"n":1,"size":"auto"}`, domain.TokenUsage{ImageCount: 3, ImageResolution: "2048x2048"}, 90000},
		{"image_default", domain.CapabilityImage, "", domain.TokenUsage{}, 20000},
		{"video_duration", domain.CapabilityVideo, "", domain.TokenUsage{VideoSeconds: 2.5, VideoResolution: "720p"}, 30000},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := &serving.Request{CapabilityType: tt.cap, TokenUsage: tt.usage, Envelope: &serving.RequestEnvelope{ClientBody: []byte(tt.body)}}
			c := &domain.RouteCandidate{CapabilityType: tt.cap, TenantMultiplier: 1}
			if got := estimateRouteCost(req, c, snapshot); got != tt.want {
				t.Fatalf("estimate=%d want %d", got, tt.want)
			}
			if req.TokenUsage != tt.usage || req.MediaUsageConfirmed {
				t.Fatal("modified billable usage")
			}
			if u := settlementUsage(req); u.ImageCount != 0 || u.VideoSeconds != 0 {
				t.Fatal("unconfirmed estimates were charged")
			}
		})
	}
}
