package dtos

// CostOverviewRequest is the JSON body for POST /dashboard/cost-overview.
// start_date/end_date are validated by the handler (YYYY-MM-DD, UTC days, at most 366 days apart).
type CostOverviewRequest struct {
	StartDate string             `json:"start_date"`
	EndDate   string             `json:"end_date"`
	Cards     []CostOverviewCard `json:"cards" validate:"dive"`
}

// CostOverviewCard describes a single card to return (provider or dimension).
type CostOverviewCard struct {
	CardType      string `json:"card_type" validate:"required,oneof=provider dimension"`
	ProviderName  string `json:"provider_name,omitempty"`  // when card_type=provider
	DimensionName string `json:"dimension_name,omitempty"` // when card_type=dimension
}
