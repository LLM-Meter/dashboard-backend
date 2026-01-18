package dtos

import (
	"time"
)

type CreateUsageEventRequest struct {
	Timestamp    time.Time             `json:"timestamp" validate:"required"`
	Model        string                `json:"model" validate:"required"`
	ProviderID   string                `json:"provider_id" validate:"required"`
	InputTokens  int64                 `json:"input_tokens" validate:"required,gte=0"`
	OutputTokens int64                 `json:"output_tokens" validate:"required,gte=0"`
	Currency     string                `json:"currency"`
	Aggregators  map[string]Aggregator `json:"aggregators" validate:"required"`
}

type Aggregator struct {
	MetricType *string `json:"metric_type,omitempty"`
	Value      string  `json:"value,omitempty"`
}

type GetTopCostsRequest struct {
	AggregatorName string `validate:"required"`
	StartDate      string `validate:"omitempty,datetime=2006-01-02"`
	EndDate        string `validate:"omitempty,datetime=2006-01-02"`
	Limit          int    `validate:"omitempty,gte=1,lte=100"`
}
