package service

type AggregationJobArgs struct {
	EventIDs        []int64 `json:"event_ids"`
	AggregationType string  `json:"aggregation_type"`
	CustomerID      int64   `json:"customer_id"`
	AggregatorName  string  `json:"aggregator_name"`
	BatchNumber     int     `json:"batch_number"`
}

func (AggregationJobArgs) Kind() string {
	return "daily_cost_aggregation"
}

