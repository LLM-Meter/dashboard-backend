package dtos

type CostSummaryCardType string

const (
	CostSummaryCardTypeProvider CostSummaryCardType = "provider"
	CostSummaryCardTypeFeature  CostSummaryCardType = "aggregator"
)

type CostSummaryCard struct {
	Type                          CostSummaryCardType `json:"type"`
	Name                          string              `json:"name"`
	TotalCost                     float64             `json:"total_cost"`
	Title                         string              `json:"title"`
	DeltaPercentageFromLastPeriod float64             `json:"delta_percentage_from_last_period"`
	Costs                         []Cost              `json:"costs"`
}

type Cost struct {
	Name   string  `json:"name"`
	Cost   float64 `json:"cost"`
	Tokens int64   `json:"tokens"`
}

type CostSummaryCardsResponse struct {
	Cards []CostSummaryCard `json:"cards"`
}
