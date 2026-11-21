package dtos

// TotalCostTimeseriesRequest holds the query parameters of GET /dashboard/total-cost-timeseries.
type TotalCostTimeseriesRequest struct {
	StartDate string
	EndDate   string
}
