package models

import "time"

type AggregationWatermark struct {
	AggregationName string     `json:"aggregation_name"`
	CustomerID      int64      `json:"customer_id"`
	AggregatorName  string     `json:"aggregator_name"`
	LastProcessedAt time.Time  `json:"last_processed_at"`
	EventsProcessed int64      `json:"events_processed"`
	LastRunAt       *time.Time `json:"last_run_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}
