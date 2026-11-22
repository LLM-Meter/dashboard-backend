package dtos

// TotalAICostByDimensionResponse is the response for GET /total-ai-cost-by-dimension.
type TotalAICostByDimensionResponse struct {
	TotalCost []TotalCostByDimensionRow `json:"total_cost"`
}

func (TotalAICostByDimensionResponse) sealedWidget() {}

// TotalCostByDimensionRow is one dimension value and its total cost.
type TotalCostByDimensionRow struct {
	DimensionValue string  `json:"dimension_value"`
	TotalCost      float64 `json:"total_cost"`
}
