package dtos

// AICostTimeseriesByDimensionRequest holds the query parameters of GET /dashboard/ai-cost-timeseries-by-dimension.
type AICostTimeseriesByDimensionRequest struct {
	StartDate string
	EndDate   string
	Dimension string
}
