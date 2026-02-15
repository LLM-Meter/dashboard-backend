package dtos

// TotalCostTimeseriesRequest is the request body for POST /total-cost-timeseries.
type TotalCostTimeseriesRequest struct {
	StartDate string `json:"start_date" validate:"required,datetime=2006-01-02"`
	EndDate   string `json:"end_date" validate:"required,datetime=2006-01-02"`
}
