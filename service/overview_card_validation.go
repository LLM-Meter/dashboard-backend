package service

import (
	"fmt"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/dtos"
)

// costOverviewCardSettingFields names card settings as CostOverviewRequest does.
var costOverviewCardSettingFields = WidgetSettingFields{
	WidgetSettingProvider:  "provider_name",
	WidgetSettingDimension: "dimension_name",
}

// overviewCardSettingFields names card settings as CreateOverviewCardRequest does.
var overviewCardSettingFields = WidgetSettingFields{
	WidgetSettingProvider:  "provider_name",
	WidgetSettingDimension: "group_by_dimension",
}

// CostOverviewCardSpec reads a cost-overview request card's settings.
func CostOverviewCardSpec(card dtos.CostOverviewCard) WidgetSpec {
	return WidgetSpec{Provider: card.ProviderName, Dimension: card.DimensionName}
}

// ValidateCostOverviewCards checks each requested card's type and settings. Unknown
// types are reported for all cards before any missing settings.
func (r *WidgetStrategyRegistry) ValidateCostOverviewCards(cards []dtos.CostOverviewCard) []apperr.FieldError {
	var errs []apperr.FieldError
	for _, card := range cards {
		errs = append(errs, r.ValidateType(WidgetKindOverviewCard, "CardType", WidgetType(card.CardType))...)
	}
	for i, card := range cards {
		strategy, ok := r.Get(WidgetKindOverviewCard, WidgetType(card.CardType))
		if !ok {
			continue
		}
		errs = append(errs, ValidateWidgetSettings(strategy, CostOverviewCardSpec(card), costOverviewCardSettingFields, fmt.Sprintf("cards[%d].", i), false)...)
	}
	return errs
}

// validateOverviewCard checks a card to be saved and returns its normalized settings.
func (r *WidgetStrategyRegistry) validateOverviewCard(req *dtos.CreateOverviewCardRequest) (providerName, groupBy *string, err error) {
	strategy, ok := r.Get(WidgetKindOverviewCard, WidgetType(req.CardType))
	if !ok {
		return nil, nil, apperr.Validation(r.ValidateType(WidgetKindOverviewCard, "CardType", WidgetType(req.CardType)))
	}
	providerName = trimmedOrNil(req.ProviderName, true)
	groupBy = trimmedOrNil(req.GroupByDimension, false)
	spec := WidgetSpec{Provider: deref(providerName), Dimension: deref(groupBy)}
	if errs := ValidateWidgetSettings(strategy, spec, overviewCardSettingFields, "", true); len(errs) > 0 {
		return nil, nil, apperr.Validation(errs)
	}
	return providerName, groupBy, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
