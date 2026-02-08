package models

type AggregatorType string

const (
	AggregatorTypeModel    AggregatorType = "model"
	AggregatorTypeMetric   AggregatorType = "metric"
	AggregatorTypeProvider AggregatorType = "provider"
)

type Aggregator struct {
	ID         int64          `json:"id"`
	Name       string         `json:"name"`
	Type       AggregatorType `json:"type"`
	CustomerID *int64         `json:"customer_id,omitempty"`
	MetricType *string        `json:"metric_type,omitempty"`
}
