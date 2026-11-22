package service

import (
	"context"
	"math"

	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

// ProviderCardStrategy builds a provider's total spend with a per-model breakdown.
type ProviderCardStrategy struct {
	costQueries repository.CostQueryRepository
}

func NewProviderCardStrategy(costQueries repository.CostQueryRepository) *ProviderCardStrategy {
	return &ProviderCardStrategy{costQueries: costQueries}
}

func (*ProviderCardStrategy) Type() models.OverviewCardType { return models.OverviewCardTypeProvider }

func (*ProviderCardStrategy) RequiredSettings() []CardSetting {
	return []CardSetting{CardSettingProvider}
}

func (s *ProviderCardStrategy) Build(ctx context.Context, q CardQuery) (dtos.CostOverviewCardResponse, error) {
	summary, err := s.costQueries.ProviderSummary(ctx, q.CustomerID, q.StartDate, q.EndDate, q.Spec.Provider)
	if err != nil {
		return nil, err
	}

	breakdown := make([]dtos.CostOverviewModelCost, len(summary.Models))
	for i, m := range summary.Models {
		breakdown[i] = dtos.CostOverviewModelCost{
			ModelName:           m.Model,
			TotalCost:           m.Cost,
			DeltaFromLastPeriod: m.Delta,
		}
	}
	return dtos.CostOverviewProviderCardResponse{
		CardType:            string(models.OverviewCardTypeProvider),
		ProviderID:          q.Spec.Provider,
		TotalCost:           summary.TotalCost,
		DeltaFromLastPeriod: summary.Delta,
		ModelBreakdown:      appendOtherModelCost(summary.TotalCost, breakdown),
	}, nil
}

// minOtherModelCost is the smallest unexplained remainder reported as an "other" model row;
// anything below it is treated as rounding noise.
const minOtherModelCost = 0.005

// appendOtherModelCost appends an "other" row for provider spend not attributed to a known
// model of that provider (unpriced models, or model names missing from llm_model).
func appendOtherModelCost(total float64, breakdown []dtos.CostOverviewModelCost) []dtos.CostOverviewModelCost {
	other := total
	for _, m := range breakdown {
		other -= m.TotalCost
	}
	other = math.Round(other*1e6) / 1e6
	if other < minOtherModelCost {
		return breakdown
	}
	return append(breakdown, dtos.CostOverviewModelCost{
		ModelName:           "other",
		TotalCost:           other,
		DeltaFromLastPeriod: nil,
	})
}
