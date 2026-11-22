package service

import (
	"context"

	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

// DimensionCardStrategy builds the five costliest values of one dimension.
type DimensionCardStrategy struct {
	costQueries repository.CostQueryRepository
}

func NewDimensionCardStrategy(costQueries repository.CostQueryRepository) *DimensionCardStrategy {
	return &DimensionCardStrategy{costQueries: costQueries}
}

func (*DimensionCardStrategy) Kind() WidgetKind { return WidgetKindOverviewCard }

func (*DimensionCardStrategy) Type() WidgetType { return WidgetTypeDimensionCard }

func (*DimensionCardStrategy) RequiredSettings() []WidgetSetting {
	return []WidgetSetting{WidgetSettingDimension}
}

func (s *DimensionCardStrategy) Build(ctx context.Context, q WidgetQuery) (dtos.WidgetResponse, error) {
	rows, err := s.costQueries.TopDimensionValues(ctx, q.CustomerID, q.StartDate, q.EndDate, q.Settings.Dimension)
	if err != nil {
		return nil, err
	}

	card := dtos.CostOverviewDimensionCardResponse{
		CardType:            string(WidgetTypeDimensionCard),
		Dimension:           q.Settings.Dimension,
		DimensionValueCosts: make([]dtos.CostOverviewDimensionRow, len(rows)),
	}
	for i, row := range rows {
		card.DimensionValueCosts[i] = dtos.CostOverviewDimensionRow{
			DimensionValue:      row.Value,
			Cost:                row.Cost,
			DeltaFromLastPeriod: row.Delta,
		}
	}
	return card, nil
}
