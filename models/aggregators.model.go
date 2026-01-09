package models

type Aggregator struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	CustomerID *int64  `json:"customer_id,omitempty"`
}

