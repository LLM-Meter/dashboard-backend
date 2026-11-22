package service

import (
	"context"

	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

// totalCostAggregatorName is the aggregator summed for total spend: every event carries
// exactly one provider tag, so this row set sums to true total spend.
const totalCostAggregatorName = "provider"

// TotalCostTimeseriesStrategy builds daily total spend (a timeseries graph without a dimension).
type TotalCostTimeseriesStrategy struct {
	costQueries repository.CostQueryRepository
}

func NewTotalCostTimeseriesStrategy(costQueries repository.CostQueryRepository) *TotalCostTimeseriesStrategy {
	return &TotalCostTimeseriesStrategy{costQueries: costQueries}
}

func (*TotalCostTimeseriesStrategy) Kind() WidgetKind { return WidgetKindTimeseriesGraph }

func (*TotalCostTimeseriesStrategy) Type() WidgetType { return WidgetTypeTotalCostTimeseries }

func (*TotalCostTimeseriesStrategy) RequiredSettings() []WidgetSetting { return nil }

func (s *TotalCostTimeseriesStrategy) Build(ctx context.Context, q WidgetQuery) (dtos.WidgetResponse, error) {
	days, err := s.costQueries.DailyTotals(ctx, q.CustomerID, q.StartDate, q.EndDate, totalCostAggregatorName)
	if err != nil {
		return nil, err
	}

	response := dtos.TotalCostTimeseriesResponse{CostTimeseries: make([]dtos.CostTimeseriesPoint, len(days))}
	for i, day := range days {
		response.CostTimeseries[i] = dtos.CostTimeseriesPoint{Date: day.Date, Cost: day.Cost}
	}
	return &response, nil
}
