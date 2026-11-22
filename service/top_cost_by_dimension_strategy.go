package service

import (
	"context"
	"fmt"

	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

// TopCostByDimensionStrategy builds total spend per value of one dimension (the top
// drivers graph). Values with no spend in range are listed last with zero cost.
type TopCostByDimensionStrategy struct {
	costQueries repository.CostQueryRepository
	aggregators repository.AggregatorRepository
}

func NewTopCostByDimensionStrategy(costQueries repository.CostQueryRepository, aggregators repository.AggregatorRepository) *TopCostByDimensionStrategy {
	return &TopCostByDimensionStrategy{costQueries: costQueries, aggregators: aggregators}
}

func (*TopCostByDimensionStrategy) Kind() WidgetKind { return WidgetKindTopCostByDimensionGraph }

func (*TopCostByDimensionStrategy) Type() WidgetType { return WidgetTypeTopCostByDimension }

func (*TopCostByDimensionStrategy) RequiredSettings() []WidgetSetting {
	return []WidgetSetting{WidgetSettingDimension}
}

func (s *TopCostByDimensionStrategy) Build(ctx context.Context, q WidgetQuery) (dtos.WidgetResponse, error) {
	possibleValues, err := s.aggregators.GetPossibleValues(ctx, q.CustomerID, q.Settings.Dimension)
	if err != nil {
		return nil, fmt.Errorf("failed to get possible values for dimension %s: %w", q.Settings.Dimension, err)
	}

	totals, err := s.costQueries.TotalsByDimension(ctx, q.CustomerID, q.StartDate, q.EndDate, q.Settings.Dimension)
	if err != nil {
		return nil, err
	}

	response := dtos.TotalAICostByDimensionResponse{TotalCost: make([]dtos.TotalCostByDimensionRow, 0, len(totals)+len(possibleValues))}
	seen := make(map[string]bool, len(totals))
	for _, total := range totals {
		seen[total.Value] = true
		response.TotalCost = append(response.TotalCost, dtos.TotalCostByDimensionRow{DimensionValue: total.Value, TotalCost: total.Cost})
	}

	for _, value := range possibleValues {
		if !seen[value] {
			seen[value] = true
			response.TotalCost = append(response.TotalCost, dtos.TotalCostByDimensionRow{DimensionValue: value})
		}
	}
	return &response, nil
}
