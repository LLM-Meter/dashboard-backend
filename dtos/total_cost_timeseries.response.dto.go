package dtos

// TotalCostTimeseriesResponse is the response for POST /total-cost-timeseries.
type TotalCostTimeseriesResponse struct {
	CostTimeseries []CostTimeseriesPoint `json:"cost_timeseries"`
}

func (TotalCostTimeseriesResponse) sealedWidget() {}

// CostTimeseriesPoint is one date/cost pair in the timeseries.
type CostTimeseriesPoint struct {
	Date string  `json:"date"`
	Cost float64 `json:"cost"`
}
