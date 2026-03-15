package models

import "time"

type TopCostByDimensionGraph struct {
	ID               int64     `json:"id"`
	CustomerID       int64     `json:"customer_id"`
	GraphName        string    `json:"graph_name"`
	GroupByDimension string    `json:"group_by_dimension"`
	Index            int       `json:"index"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}
