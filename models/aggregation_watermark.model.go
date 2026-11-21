package models

import "time"

type AggregationWatermark struct {
	ID                      int64      `json:"id"`
	AggregationName         string     `json:"aggregation_name"`
	CustomerID              int64      `json:"customer_id"`
	LastProcessedIngestedAt *time.Time `json:"last_processed_ingested_at"`
	CreatedAt               time.Time  `json:"created_at"`
	UpdatedAt               time.Time  `json:"updated_at"`
}
