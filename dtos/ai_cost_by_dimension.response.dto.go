package dtos

// AICostTimeseriesByDimensionResponse is the response for GET /ai-cost-timeseries-by-dimension.
type AICostTimeseriesByDimensionResponse struct {
	CostTimeseries []CostTimeseriesByDimensionDay `json:"cost_timeseries"`
}

func (AICostTimeseriesByDimensionResponse) sealedWidget() {}

// CostTimeseriesByDimensionDay is one date with its dimension value costs.
type CostTimeseriesByDimensionDay struct {
	Date            string               `json:"date"`
	DimensionValues []DimensionValueCost `json:"dimension_values"`
}

// DimensionValueCost is one dimension value and its cost.
type DimensionValueCost struct {
	DimensionValue string  `json:"dimension_value"`
	Cost           float64 `json:"cost"`
}
