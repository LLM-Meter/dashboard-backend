package dtos

import "github.com/LLM-Meter/dashboard-backend/models"

type CreateTimeseriesGraphRequest struct {
	GraphName        string  `json:"graph_name" validate:"required"`
	GroupByDimension *string `json:"group_by_dimension,omitempty"`
	Index            *int    `json:"index" validate:"omitempty,gte=0"`
}

type GetTimeseriesGraphsResponse struct {
	TimeseriesGraphs []models.TimeseriesGraph `json:"timeseries_graphs"`
}

type CreateTimeseriesGraphResponse struct {
	TimeseriesGraph models.TimeseriesGraph `json:"timeseries_graph"`
}
