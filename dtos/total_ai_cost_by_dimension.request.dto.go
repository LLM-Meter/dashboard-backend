package dtos

// TotalAICostByDimensionRequest is the request body for GET /total-ai-cost-by-dimension.
type TotalAICostByDimensionRequest struct {
	StartDate string `json:"start_date" validate:"required,datetime=2006-01-02"`
	EndDate   string `json:"end_date" validate:"required,datetime=2006-01-02"`
	Dimension string `json:"dimension" validate:"required"`
}
