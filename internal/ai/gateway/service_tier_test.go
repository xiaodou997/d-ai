package gateway

import (
	"testing"

	"xiaodou/dai/internal/ai/domain"
)

func TestParseServiceTier_DefaultsToStandard(t *testing.T) {
	tier, err := parseServiceTier([]byte(`{"model":"gpt-5.5"}`), "application/json")
	if err != nil {
		t.Fatalf("parse service tier: %v", err)
	}
	if tier != domain.ServiceTierStandard {
		t.Fatalf("tier = %s, want standard", tier)
	}
}

func TestParseServiceTier_PriorityIsFast(t *testing.T) {
	tier, err := parseServiceTier([]byte(`{"model":"gpt-5.5","service_tier":"priority"}`), "application/json")
	if err != nil {
		t.Fatalf("parse service tier: %v", err)
	}
	if tier != domain.ServiceTierFast {
		t.Fatalf("tier = %s, want fast", tier)
	}
}

func TestParseServiceTier_Invalid(t *testing.T) {
	for _, name := range []string{"premium", "unknown"} {
		if _, err := parseServiceTier([]byte(`{"model":"example","service_tier":"`+name+`"}`), "application/json"); err == nil {
			t.Errorf("unconfigured service tier %q accepted", name)
		}
	}
}
