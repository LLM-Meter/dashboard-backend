package dtos

// CostOverviewResponse is the response for POST /dashboard/cost-overview.
type CostOverviewResponse struct {
	Cards []CostOverviewCardResponse `json:"cards"`
}

// CostOverviewCardResponse is implemented by provider and dimension cards.
// Use CostOverviewProviderCardResponse or CostOverviewDimensionCardResponse when building the slice.
type CostOverviewCardResponse interface {
	WidgetResponse
	sealedCostOverviewCard()
}

// CostOverviewProviderCardResponse is a provider card: costs by provider with model breakdown.
// DeltaFromLastPeriod is null when the previous period had no spend.
type CostOverviewProviderCardResponse struct {
	CardType            string                  `json:"card_type"` // "provider"
	ProviderID          string                  `json:"provider_id"`
	TotalCost           float64                 `json:"total_cost"`
	DeltaFromLastPeriod *float64                `json:"delta_from_last_period"`
	ModelBreakdown      []CostOverviewModelCost `json:"model_breakdown"`
}

func (CostOverviewProviderCardResponse) sealedCostOverviewCard() {}
func (CostOverviewProviderCardResponse) sealedWidget()           {}

// CostOverviewDimensionCardResponse is a dimension card: costs by dimension value.
type CostOverviewDimensionCardResponse struct {
	CardType            string                     `json:"card_type"` // "dimension"
	Dimension           string                     `json:"dimension"`
	DimensionValueCosts []CostOverviewDimensionRow `json:"dimension_value_costs"`
}

func (CostOverviewDimensionCardResponse) sealedCostOverviewCard() {}
func (CostOverviewDimensionCardResponse) sealedWidget()           {}

// CostOverviewModelCost is one row in provider card model breakdown.
type CostOverviewModelCost struct {
	ModelName           string   `json:"model_name"`
	TotalCost           float64  `json:"total_cost"`
	DeltaFromLastPeriod *float64 `json:"delta_from_last_period"`
}

// CostOverviewDimensionRow is one row in dimension card.
type CostOverviewDimensionRow struct {
	DimensionValue      string   `json:"dimension_value"`
	Cost                float64  `json:"cost"`
	DeltaFromLastPeriod *float64 `json:"delta_from_last_period"`
}
