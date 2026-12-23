package postgres

import (
	"math"
	"testing"

	"xiaodou/dai/internal/ai/domain"
)

func TestEncodeTokenPriceTiersReturnsMarshalError(t *testing.T) {
	_, err := encodeTokenPriceTiers([]domain.TokenPriceTier{{InputPerToken: math.Inf(1)}})
	if err == nil {
		t.Fatal("expected non-JSON token price to fail encoding")
	}
}

func TestDecodeTokenPriceTiersReturnsUnmarshalError(t *testing.T) {
	_, err := decodeTokenPriceTiers([]byte(`{"input_per_token":`))
	if err == nil {
		t.Fatal("expected malformed token price tiers to fail decoding")
	}
}

func TestTokenPriceTierRoundTripPreservesOptionalTTLRate(t *testing.T) {
	free := 0.0
	tiers := []domain.TokenPriceTier{{CacheWrite1hPerToken: &free}}
	data, err := encodeTokenPriceTiers(tiers)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeTokenPriceTiers(data)
	if err != nil || len(decoded) != 1 || decoded[0].CacheWrite1hPerToken == nil || *decoded[0].CacheWrite1hPerToken != 0 {
		t.Fatalf("explicit zero TTL rate lost: %+v %v", decoded, err)
	}
	legacy, err := decodeTokenPriceTiers([]byte(`[{"input_per_token":1}]`))
	if err != nil || len(legacy) != 1 || legacy[0].CacheWrite1hPerToken != nil {
		t.Fatalf("legacy TTL changed: %+v %v", legacy, err)
	}
}
