package service

import (
	"context"

	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

// DimensionCardStrategy builds the five costliest values of one dimension.
type DimensionCardStrategy struct {
	costQueries repository.CostQueryRepository
}

func NewDimensionCardStrategy(costQueries repository.CostQueryRepository) *DimensionCardStrategy {
	return &DimensionCardStrategy{costQueries: costQueries}
}

func (*DimensionCardStrategy) Type() models.OverviewCardType { return models.OverviewCardTypeDimension }

func (*DimensionCardStrategy) RequiredSettings() []CardSetting {
	return []CardSetting{CardSettingDimension}
}

func (s *DimensionCardStrategy) Build(ctx context.Context, q CardQuery) (dtos.CostOverviewCardResponse, error) {
	rows, err := s.costQueries.TopDimensionValues(ctx, q.CustomerID, q.StartDate, q.EndDate, q.Spec.Dimension)
	if err != nil {
		return nil, err
	}

	card := dtos.CostOverviewDimensionCardResponse{
		CardType:            string(models.OverviewCardTypeDimension),
		Dimension:           q.Spec.Dimension,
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
