package pricing

import (
	"math"
	"strings"

	"github.com/LLM-Meter/dashboard-backend/models"
)

const (
	TierStandard = "standard"
	TierBatch    = "batch"
	TierFlex     = "flex"
	TierPriority = "priority"
)

// NormalizeTier lower-cases tier and maps unknown values to standard.
func NormalizeTier(tier string) string {
	switch t := strings.ToLower(strings.TrimSpace(tier)); t {
	case TierStandard, TierBatch, TierFlex, TierPriority:
		return t
	default:
		return TierStandard
	}
}

// ComputeCost returns the USD cost rounded to 6 decimals.
// Only the batch tier is discounted; flex and priority are billed at standard
// rates (known limitation).
func ComputeCost(u NormalizedUsage, p *models.LLMModel, tier string) float64 {
	in := p.InputCostPer1M
	cached := coalesce(in, p.CachedInputCostPer1M)
	write5m := coalesce(in, p.CacheWriteCostPer1M)
	write1h := coalesce(in, p.CacheWrite1hCostPer1M, p.CacheWriteCostPer1M)
	out := p.OutputCostPer1M

	raw := (float64(u.InputTokens)*in +
		float64(u.CachedInputTokens)*cached +
		float64(u.CacheWriteTokens)*write5m +
		float64(u.CacheWrite1hTokens)*write1h +
		float64(u.OutputTokens)*out) / 1_000_000

	multiplier := 1.0
	if tier == TierBatch {
		multiplier = p.BatchMultiplier
	}
	return Round6(raw * multiplier)
}

// Round6 rounds half away from zero to 6 decimal places.
func Round6(x float64) float64 {
	return math.Round(x*1e6) / 1e6
}

func coalesce(fallback float64, values ...*float64) float64 {
	for _, v := range values {
		if v != nil {
			return *v
		}
	}
	return fallback
}
