package dtos

// CostOverviewRequest is the GET request body for /cost_overview (filters in body).
type CostOverviewRequest struct {
	StartDate string             `json:"start_date" validate:"required,datetime=2006-01-02"`
	EndDate   string             `json:"end_date" validate:"required,datetime=2006-01-02"`
	Cards     []CostOverviewCard `json:"cards" validate:"dive"`
}

// CostOverviewCard describes a single card to return (provider or dimension).
type CostOverviewCard struct {
	CardType      string `json:"card_type" validate:"required,oneof=provider dimension"`
	ProviderName  string `json:"provider_name,omitempty"`  // when card_type=provider
	DimensionName string `json:"dimension_name,omitempty"` // when card_type=dimension
}
