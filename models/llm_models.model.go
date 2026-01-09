package models

import "time"

type LLMModel struct {
	Provider        string     `json:"provider"`
	Model           string     `json:"model"`
	InputCostPer1M  float64    `json:"input_cost_per_1m"`
	OutputCostPer1M float64    `json:"output_cost_per_1m"`
	EffectiveFrom   time.Time  `json:"effective_from"`
	EffectiveTo     *time.Time `json:"effective_to"`
}

