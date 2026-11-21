package models

import "time"

type OverviewCardType string

const (
	OverviewCardTypeProvider  OverviewCardType = "provider"
	OverviewCardTypeDimension OverviewCardType = "dimension"
)

type OverviewCard struct {
	ID               int64            `json:"id"`
	CustomerID       int64            `json:"customer_id"`
	CardType         OverviewCardType `json:"card_type"`
	CardName         string           `json:"card_name"`
	ProviderName     *string          `json:"provider_name,omitempty"`
	GroupByDimension *string          `json:"group_by_dimension,omitempty"`
	Index            int              `json:"index"`
	CreatedAt        time.Time        `json:"created_at"`
	UpdatedAt        time.Time        `json:"updated_at"`
}
