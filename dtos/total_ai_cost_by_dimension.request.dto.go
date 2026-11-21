package dtos

// TotalAICostByDimensionRequest holds the query parameters of GET /dashboard/total-ai-cost-by-dimension.
type TotalAICostByDimensionRequest struct {
	StartDate string
	EndDate   string
	Dimension string
}
