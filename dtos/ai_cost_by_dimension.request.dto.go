package dtos

// AICostTimeseriesByDimensionRequest is the query params for GET /ai-cost-timeseries-by-dimension.
type AICostTimeseriesByDimensionRequest struct {
	StartDate string `json:"start_date" validate:"required,datetime=2006-01-02"`
	EndDate   string `json:"end_date" validate:"required,datetime=2006-01-02"`
	Dimension string `json:"dimension" validate:"required"`
}
