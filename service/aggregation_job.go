package service

type AggregationJobArgs struct {
	CustomerID int64 `json:"customer_id"`
}

func (AggregationJobArgs) Kind() string {
	return "daily_cost_aggregation"
}
