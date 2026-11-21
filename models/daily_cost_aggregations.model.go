package models

import "time"

type DailyCostAggregation struct {
	CustomerID        int64     `json:"customer_id"`
	Date              time.Time `json:"date"`
	AggregatorName    string    `json:"aggregator_name"`
	AggregatorValue   string    `json:"aggregator_value"`
	Cost              float64   `json:"cost"`
	OutputTokens      int64     `json:"output_tokens"`
	InputTokens       int64     `json:"input_tokens"`
	CachedInputTokens int64     `json:"cached_input_tokens"`
	CacheWriteTokens  int64     `json:"cache_write_tokens"`
	ReasoningTokens   int64     `json:"reasoning_tokens"`
	EventCount        int64     `json:"event_count"`
	Currency          string    `json:"currency"`
	AggregatorID      *int64    `json:"aggregator_id"`
	AggregatorType    string    `json:"aggregator_type"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}
