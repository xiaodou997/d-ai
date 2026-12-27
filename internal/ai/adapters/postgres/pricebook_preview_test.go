package postgres

import (
	"context"
	"errors"
	"testing"

	"xiaodou/dai/internal/ai/billingcontrol"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/dbtest"
)

func TestPricePreviewUsesSettlementTiersCachesAndRounding(t *testing.T) {
	threshold := 100
	hourly := 5e-6
	entry := domain.PriceBookEntry{CapabilityType: "chat", TokenPriceTiers: []domain.TokenPriceTier{
		{UpToInputTokens: &threshold, InputPerToken: 1e-6, OutputPerToken: 2e-6, CacheReadPerToken: 0.5e-6, CacheWritePerToken: 3e-6, CacheWrite1hPerToken: &hourly, UltraFast: &domain.TokenRates{InputPerToken: 10e-6, OutputPerToken: 20e-6, CacheReadPerToken: 5e-6, CacheWritePerToken: 30e-6}},
		{InputPerToken: 1.5e-6, UltraFast: &domain.TokenRates{InputPerToken: 3e-6}},
	}}
	sample := billingcontrol.PriceSample{InputTokens: 100, OutputTokens: 2, CacheReadTokens: 20, CacheWriteTokens: 10, CacheWrite1hTokens: 4}
	quote, err := quoteSample(entry, sample)
	// 70 non-cached + 4 output + 10 read + 18 default writes + 20 long writes.
	if err != nil || quote.CostMicro != 122 || quote.TokenTier != 1 {
		t.Fatalf("standard=%+v err=%v", quote, err)
	}
	sample.UltraFast = true
	quote, err = quoteSample(entry, sample)
	if err != nil || quote.CostMicro != 1140 || quote.TokenTier != 1 {
		t.Fatalf("premium=%+v err=%v", quote, err)
	}
	quote, err = quoteSample(entry, billingcontrol.PriceSample{InputTokens: 101})
	if err != nil || quote.CostMicro != 152 || quote.TokenTier != 2 {
		t.Fatalf("second tier=%+v err=%v", quote, err)
	}
	if entry.TokenPriceTiers[0].InputPerToken != 1e-6 {
		t.Fatal("preview changed the original tariff")
	}
}

func TestPricePreviewUsesMediaUnits(t *testing.T) {
	image := domain.PriceBookEntry{CapabilityType: "image", ImageDefaultPrice: 0.002, ImagePrices: []domain.ResolutionUSDPrice{{Resolution: "4k", Price: 0.013}}}
	quote, err := quoteSample(image, billingcontrol.PriceSample{Resolution: "auto", ImageCount: 2})
	if err != nil || quote.CostMicro != 26000 || quote.Resolution != "4k" || quote.DefaultPrice {
		t.Fatalf("auto=%+v err=%v", quote, err)
	}
	quote, err = quoteSample(image, billingcontrol.PriceSample{Resolution: "1024x1024", ImageCount: 2})
	if err != nil || quote.CostMicro != 4000 || !quote.DefaultPrice {
		t.Fatalf("fallback=%+v err=%v", quote, err)
	}
	video := domain.PriceBookEntry{CapabilityType: "video", VideoDefaultPrice: 0.2, VideoPrices: []domain.ResolutionUSDPrice{{Resolution: "720p", Price: 0.05}}}
	quote, err = quoteSample(video, billingcontrol.PriceSample{Resolution: "720p", VideoSeconds: 1.25})
	if err != nil || quote.CostMicro != 62500 || quote.Resolution != "720p" {
		t.Fatalf("video=%+v err=%v", quote, err)
	}
}

func TestPricePreviewIsOwnerScopedAndReadOnly(t *testing.T) {
	ctx := context.Background()
	pool, cleanup, err := dbtest.OpenIsolatedSchemaPool(ctx, dbtest.PoolOptions{MaxConns: 2})
	if err != nil {
		t.Skipf("database unavailable: %v", err)
	}
	t.Cleanup(func() { _ = cleanup(context.Background()) })
	repo := NewPriceBookRepo(NewQueries(pool), pool)
	service := billingcontrol.New(repo, nil)
	book, err := service.CreateTenantPriceBook(ctx, "t1", "示例", "")
	if err != nil {
		t.Fatal(err)
	}
	current := domain.PriceBookEntry{PriceBookID: book.ID, ModelCode: "shared", CapabilityType: "image", ImageDefaultPrice: 0.004}
	if _, err = service.UpsertTenantEntry(ctx, "t1", current); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO ai_groups (tenant_id,name,retail_price_book_id) VALUES ('t1','visible',$1),('t2','unrelated',$1)`, book.ID); err != nil {
		t.Fatal(err)
	}
	readRevision := func() int64 {
		t.Helper()
		var n int64
		if err := pool.QueryRow(ctx, `SELECT revision FROM ai_price_books WHERE id=$1`, book.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := readRevision()
	proposed := current
	proposed.ImageDefaultPrice = 0.002
	sample := billingcontrol.PriceSample{ImageCount: 3}
	if _, err = service.PreviewTenantEntry(ctx, "t2", proposed, sample); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("foreign tenant: %v", err)
	}
	if _, err = service.PreviewEntry(ctx, proposed, sample); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("wrong book scope: %v", err)
	}
	result, err := service.PreviewTenantEntry(ctx, "t1", proposed, sample)
	if err != nil || result.Current == nil || result.Current.CostMicro != 12000 || result.Proposed.CostMicro != 6000 || result.DeltaMicro == nil || *result.DeltaMicro != -6000 || result.BoundGroups != 1 {
		t.Fatalf("comparison=%+v err=%v", result, err)
	}
	proposed.ModelCode = "new"
	result, err = service.PreviewTenantEntry(ctx, "t1", proposed, sample)
	if err != nil || result.Current != nil || result.DeltaMicro != nil || result.CurrentStatus != "missing_entry" {
		t.Fatalf("new=%+v err=%v", result, err)
	}
	entries, err := repo.ListEntries(ctx, book.ID)
	if err != nil || len(entries) != 1 || entries[0].ImageDefaultPrice != current.ImageDefaultPrice || readRevision() != before {
		t.Fatalf("preview changed book: %+v %v", entries, err)
	}

	platform, err := service.CreatePriceBook(ctx, "平台测试", "")
	if err != nil {
		t.Fatal(err)
	}
	old := domain.PriceBookEntry{PriceBookID: platform.ID, ModelCode: "shared", CapabilityType: "chat", TokenPriceTiers: []domain.TokenPriceTier{{InputPerToken: 1e-6}}}
	if _, err = service.UpsertEntry(ctx, old); err != nil {
		t.Fatal(err)
	}
	old.TokenPriceTiers[0].UltraFast = &domain.TokenRates{InputPerToken: 2e-6}
	result, err = service.PreviewEntry(ctx, old, billingcontrol.PriceSample{InputTokens: 100, UltraFast: true})
	if err != nil || result.CurrentStatus != "missing_ultra_fast" || result.DeltaMicro != nil || result.Proposed.CostMicro != 200 {
		t.Fatalf("new premium line: %+v %v", result, err)
	}
}
