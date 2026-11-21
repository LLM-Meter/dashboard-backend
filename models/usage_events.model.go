package models

import (
	"time"
)

const (
	CostSourceComputed = "computed"
	CostSourceClient   = "client"
	CostSourceUnpriced = "unpriced"
)

type UsageEvent struct {
	ID                 int64             `json:"id"`
	EventID            string            `json:"event_id"`
	Timestamp          time.Time         `json:"timestamp"`
	IngestedAt         time.Time         `json:"ingested_at"`
	Model              string            `json:"model"`
	PricedModel        *string           `json:"priced_model"`
	ProviderID         *string           `json:"provider_id,omitempty"`
	CustomerID         int64             `json:"customer_id"`
	InputTokens        int64             `json:"input_tokens"`
	CachedInputTokens  int64             `json:"cached_input_tokens"`
	CacheWriteTokens   int64             `json:"cache_write_tokens"`
	CacheWrite1hTokens int64             `json:"cache_write_1h_tokens"`
	OutputTokens       int64             `json:"output_tokens"`
	ReasoningTokens    int64             `json:"reasoning_tokens"`
	ServiceTier        string            `json:"service_tier"`
	Cost               float64           `json:"cost"`
	CostSource         string            `json:"cost_source"`
	Currency           string            `json:"currency"`
	Aggregators        map[string]string `json:"aggregators"`
}
