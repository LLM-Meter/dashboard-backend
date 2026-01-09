package handler

import (
	"encoding/json"
	"time"
)

type CreateUsageEventRequest struct {
	Timestamp    *time.Time      `json:"timestamp"`
	Model        string          `json:"model" validate:"required"`
	ProviderID   string          `json:"provider_id" validate:"required"`
	CustomerID   int64           `json:"customer_id" validate:"required,gt=0"`
	InputTokens  int64           `json:"input_tokens" validate:"gte=0"`
	OutputTokens int64           `json:"output_tokens" validate:"gte=0"`
	Cost         float64         `json:"cost" validate:"gte=0"`
	Currency     string          `json:"currency"`
	Aggregators  json.RawMessage `json:"aggregators" validate:"required"`
}

type GetTopCostsRequest struct {
	CustomerID     int64  `validate:"required,gt=0"`
	AggregatorName string `validate:"required"`
	StartDate      string `validate:"omitempty,datetime=2006-01-02"`
	EndDate        string `validate:"omitempty,datetime=2006-01-02"`
	Limit          int    `validate:"omitempty,gte=1,lte=100"`
}

