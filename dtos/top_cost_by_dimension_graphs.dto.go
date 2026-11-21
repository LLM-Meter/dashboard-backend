package dtos

import "github.com/LLM-Meter/dashboard-backend/models"

type CreateTopCostByDimensionGraphRequest struct {
	GraphName        string `json:"graph_name" validate:"required"`
	GroupByDimension string `json:"group_by_dimension" validate:"required"`
	Index            *int   `json:"index" validate:"omitempty,gte=0"`
}

type GetTopCostByDimensionGraphsResponse struct {
	TopCostByDimensionGraphs []models.TopCostByDimensionGraph `json:"top_cost_by_dimension_graphs"`
}

type CreateTopCostByDimensionGraphResponse struct {
	TopCostByDimensionGraph models.TopCostByDimensionGraph `json:"top_cost_by_dimension_graph"`
}
