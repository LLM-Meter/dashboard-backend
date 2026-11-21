package models

import "time"

type LLMModel struct {
	Provider              string     `json:"provider"`
	Model                 string     `json:"model"`
	ProviderDisplayName   *string    `json:"provider_display_name,omitempty"`
	ModelDisplayName      *string    `json:"model_display_name,omitempty"`
	InputCostPer1M        float64    `json:"input_cost_per_1m"`
	OutputCostPer1M       float64    `json:"output_cost_per_1m"`
	CachedInputCostPer1M  *float64   `json:"cached_input_cost_per_1m"`
	CacheWriteCostPer1M   *float64   `json:"cache_write_cost_per_1m"`
	CacheWrite1hCostPer1M *float64   `json:"cache_write_1h_cost_per_1m"`
	BatchMultiplier       float64    `json:"batch_multiplier"`
	EffectiveFrom         time.Time  `json:"effective_from"`
	EffectiveTo           *time.Time `json:"effective_to"`
}
