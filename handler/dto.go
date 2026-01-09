package handler

import (
	"encoding/json"
	"time"
)

type CreateUsageEventRequest struct {
	Timestamp    *time.Time      `json:"timestamp"`
	Model        string          `json:"model" validate:"required"`
	ProviderID   string          `json:"provider_id" validate:"required"`
	InputTokens  int64           `json:"input_tokens" validate:"gte=0"`
	OutputTokens int64           `json:"output_tokens" validate:"gte=0"`
	Cost         float64         `json:"cost" validate:"gte=0"`
	Currency     string          `json:"currency"`
	Aggregators  json.RawMessage `json:"aggregators" validate:"required"`
}

type GetTopCostsRequest struct {
	AggregatorName string `validate:"required"`
	StartDate      string `validate:"omitempty,datetime=2006-01-02"`
	EndDate        string `validate:"omitempty,datetime=2006-01-02"`
	Limit          int    `validate:"omitempty,gte=1,lte=100"`
}

