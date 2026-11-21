package dtos

import (
	"encoding/json"
	"time"
)

// CreateUsageEventRequest is validated by hand in service/usage_event_validation.go.
type CreateUsageEventRequest struct {
	EventID     *string               `json:"event_id"`
	Timestamp   *time.Time            `json:"timestamp"`
	Provider    string                `json:"provider"`
	ProviderID  string                `json:"provider_id"` // deprecated alias of Provider
	Model       string                `json:"model"`
	UsageFormat *string               `json:"usage_format"`
	Usage       json.RawMessage       `json:"usage"`
	ServiceTier *string               `json:"service_tier"`
	Cost        *float64              `json:"cost"`
	Aggregators map[string]Aggregator `json:"aggregators"`
}

// CreateUsageEventBatchRequest keeps events raw so one malformed event is rejected on its own.
type CreateUsageEventBatchRequest struct {
	Events []json.RawMessage `json:"events"`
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
