package dtos

import "github.com/LLM-Meter/dashboard-backend/models"

type CreateOverviewCardRequest struct {
	CardType         models.OverviewCardType `json:"card_type" validate:"required,oneof=provider dimension"`
	CardName         string                  `json:"card_name" validate:"required"`
	ProviderName     *string                 `json:"provider_name,omitempty"`
	GroupByDimension *string                 `json:"group_by_dimension,omitempty"`
	Index            *int                    `json:"index" validate:"omitempty,gte=0"`
}

type GetOverviewCardsResponse struct {
	OverviewCards []models.OverviewCard `json:"overview_cards"`
}

type CreateOverviewCardResponse struct {
	OverviewCard models.OverviewCard `json:"overview_card"`
}
