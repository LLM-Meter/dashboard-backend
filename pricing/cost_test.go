package pricing

import (
	"math"
	"testing"

	"github.com/LLM-Meter/dashboard-backend/models"
)

func f64(v float64) *float64 { return &v }

// Prices mirror migrations/seed_data.sql.
var (
	claudeSonnet45 = &models.LLMModel{
		Model: "claude-sonnet-4-5", InputCostPer1M: 3.00, OutputCostPer1M: 15.00,
		CachedInputCostPer1M: f64(0.30), CacheWriteCostPer1M: f64(3.75), CacheWrite1hCostPer1M: f64(6.00),
		BatchMultiplier: 0.5,
	}
	gpt4o = &models.LLMModel{
		Model: "gpt-4o", InputCostPer1M: 2.50, OutputCostPer1M: 10.00,
		CachedInputCostPer1M: f64(1.25), BatchMultiplier: 0.5,
	}
	gemini25Flash = &models.LLMModel{
		Model: "gemini-2.5-flash", InputCostPer1M: 0.30, OutputCostPer1M: 2.50,
		CachedInputCostPer1M: f64(0.03), BatchMultiplier: 0.5,
	}
	textEmbedding3Small = &models.LLMModel{
		Model: "text-embedding-3-small", InputCostPer1M: 0.02, OutputCostPer1M: 0,
		BatchMultiplier: 0.5,
	}
)

func TestComputeCost(t *testing.T) {
	tests := []struct {
		name  string
		price *models.LLMModel
		usage NormalizedUsage
		tier  string
		want  float64
	}{
		{
			name:  "C1 claude-sonnet-4-5 with 5m cache writes",
			price: claudeSonnet45,
			usage: NormalizedUsage{InputTokens: 1200, CachedInputTokens: 8000, CacheWriteTokens: 2000, OutputTokens: 450},
			tier:  TierStandard,
			want:  0.020250,
		},
		{
			name:  "C2 claude-sonnet-4-5 with 5m and 1h cache writes",
			price: claudeSonnet45,
			usage: NormalizedUsage{InputTokens: 1200, CachedInputTokens: 8000, CacheWriteTokens: 1500, CacheWrite1hTokens: 500, OutputTokens: 450},
			tier:  TierStandard,
			want:  0.021375,
		},
		{
			name:  "C3 gpt-4o standard",
			price: gpt4o,
			usage: NormalizedUsage{InputTokens: 2000, CachedInputTokens: 8000, OutputTokens: 500},
			tier:  TierStandard,
			want:  0.020000,
		},
		{
			name:  "C4 gpt-4o batch",
			price: gpt4o,
			usage: NormalizedUsage{InputTokens: 2000, CachedInputTokens: 8000, OutputTokens: 500},
			tier:  TierBatch,
			want:  0.010000,
		},
		{
			// (1000*0.30 + 4000*0.03 + 500*2.50) / 1e6
			name:  "C5 gemini-2.5-flash",
			price: gemini25Flash,
			usage: NormalizedUsage{InputTokens: 1000, CachedInputTokens: 4000, OutputTokens: 500},
			tier:  TierStandard,
			want:  0.001670,
		},
		{
			name:  "C6 text-embedding-3-small cached price falls back to input",
			price: textEmbedding3Small,
			usage: NormalizedUsage{InputTokens: 1000, CachedInputTokens: 500},
			tier:  TierStandard,
			want:  0.000030,
		},
		{
			name:  "reasoning tokens are not billed on top of output",
			price: gpt4o,
			usage: NormalizedUsage{OutputTokens: 1000, ReasoningTokens: 400},
			tier:  TierStandard,
			want:  0.010000,
		},
		{
			name:  "flex and priority are billed at standard rates",
			price: gpt4o,
			usage: NormalizedUsage{InputTokens: 2000, CachedInputTokens: 8000, OutputTokens: 500},
			tier:  TierFlex,
			want:  0.020000,
		},
		{
			name: "1h write falls back to 5m write price",
			price: &models.LLMModel{
				InputCostPer1M: 1, CacheWriteCostPer1M: f64(2), BatchMultiplier: 0.5,
			},
			usage: NormalizedUsage{CacheWrite1hTokens: 1_000_000},
			tier:  TierStandard,
			want:  2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ComputeCost(tt.usage, tt.price, tt.tier)
			if math.Abs(got-tt.want) > 1e-12 {
				t.Fatalf("got %.9f, want %.9f", got, tt.want)
			}
		})
	}
}

func TestNormalizeTier(t *testing.T) {
	tests := map[string]string{
		"":          TierStandard,
		"standard":  TierStandard,
		" Batch ":   TierBatch,
		"flex":      TierFlex,
		"PRIORITY":  TierPriority,
		"scale":     TierStandard,
		"on_demand": TierStandard,
	}
	for in, want := range tests {
		if got := NormalizeTier(in); got != want {
			t.Errorf("NormalizeTier(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRound6(t *testing.T) {
	if got := Round6(0.0000005); got != 0.000001 {
		t.Fatalf("half should round up, got %v", got)
	}
	if got := Round6(1.23456749); got != 1.234567 {
		t.Fatalf("got %v", got)
	}
}
