package models

import "time"

type LLMModel struct {
	Provider            string     `json:"provider"`
	ProviderDisplayName *string    `json:"provider_display_name,omitempty"`
	ModelDisplayName    *string    `json:"model_display_name,omitempty"`
	Model               string     `json:"model"`
	InputCostPer1M      float64    `json:"input_cost_per_1m"`
	OutputCostPer1M     float64    `json:"output_cost_per_1m"`
	EffectiveFrom       *time.Time `json:"effective_from"`
	EffectiveTo         *time.Time `json:"effective_to"`
}
