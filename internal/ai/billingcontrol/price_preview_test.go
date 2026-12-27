package billingcontrol

import (
	"math"
	"testing"

	"xiaodou/dai/internal/ai/domain"
)

func TestPriceSampleRejectsImpossibleOrMixedUsage(t *testing.T) {
	for _, tc := range []struct {
		capability string
		sample     PriceSample
	}{
		{"chat", PriceSample{}},
		{"chat", PriceSample{InputTokens: 50, CacheReadTokens: 10, CacheWriteTokens: 41}},
		{"chat", PriceSample{InputTokens: 100, CacheWriteTokens: 3, CacheWrite1hTokens: 4}},
		{"chat", PriceSample{InputTokens: 50, UltraFast: true}},
		{"chat", PriceSample{InputTokens: 1, OutputTokens: -1}},
		{"chat", PriceSample{InputTokens: 10000001}},
		{"embedding", PriceSample{InputTokens: 1, ImageCount: 1}},
		{"image", PriceSample{ImageCount: 1, Resolution: "4k"}},
		{"image", PriceSample{ImageCount: 1, OutputTokens: 5}},
		{"image", PriceSample{ImageCount: 1001}},
		{"video", PriceSample{VideoSeconds: math.NaN()}},
		{"video", PriceSample{VideoSeconds: 0}},
		{"video", PriceSample{VideoSeconds: 12, ImageCount: 1}},
		{"audio_tts", PriceSample{InputTokens: 9}},
	} {
		if err := validatePriceSample(domain.PriceBookEntry{CapabilityType: tc.capability}, tc.sample); err == nil {
			t.Errorf("accepted %s %+v", tc.capability, tc.sample)
		}
	}
}
