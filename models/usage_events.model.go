package models

import (
	"time"
)

type UsageEvent struct {
	ID           int64             `json:"id"`
	Timestamp    time.Time         `json:"timestamp"`
	Model        string            `json:"model"`
	ProviderID   *string           `json:"provider_id,omitempty"`
	CustomerID   int64             `json:"customer_id"`
	InputTokens  int64             `json:"input_tokens"`
	OutputTokens int64             `json:"output_tokens"`
	Cost         float64           `json:"cost"`
	Currency     string            `json:"currency"`
	Aggregators  map[string]string `json:"aggregators"`
}
