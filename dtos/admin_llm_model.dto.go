package dtos

import (
	"time"

	"github.com/LLM-Meter/dashboard-backend/models"
)

type CreateLLMModelVersionRequest struct {
	Provider              string     `json:"provider"`
	Model                 string     `json:"model"`
	ProviderDisplayName   *string    `json:"provider_display_name"`
	ModelDisplayName      *string    `json:"model_display_name"`
	InputCostPer1M        *float64   `json:"input_cost_per_1m"`
	OutputCostPer1M       *float64   `json:"output_cost_per_1m"`
	CachedInputCostPer1M  *float64   `json:"cached_input_cost_per_1m"`
	CacheWriteCostPer1M   *float64   `json:"cache_write_cost_per_1m"`
	CacheWrite1hCostPer1M *float64   `json:"cache_write_1h_cost_per_1m"`
	BatchMultiplier       *float64   `json:"batch_multiplier"`
	EffectiveFrom         *time.Time `json:"effective_from"`
}

// PatchLLMModelRequest identifies the open version by provider+model; omitted or null fields are unchanged.
type PatchLLMModelRequest struct {
	Provider              string   `json:"provider"`
	Model                 string   `json:"model"`
	ProviderDisplayName   *string  `json:"provider_display_name"`
	ModelDisplayName      *string  `json:"model_display_name"`
	InputCostPer1M        *float64 `json:"input_cost_per_1m"`
	OutputCostPer1M       *float64 `json:"output_cost_per_1m"`
	CachedInputCostPer1M  *float64 `json:"cached_input_cost_per_1m"`
	CacheWriteCostPer1M   *float64 `json:"cache_write_cost_per_1m"`
	CacheWrite1hCostPer1M *float64 `json:"cache_write_1h_cost_per_1m"`
	BatchMultiplier       *float64 `json:"batch_multiplier"`
}

type ListLLMModelsResponse struct {
	LLMModels []models.LLMModel `json:"llm_models"`
}
