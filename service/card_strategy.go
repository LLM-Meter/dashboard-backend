package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/models"
)

// CardSetting is one user-chosen input of an overview card. Each request names it in
// its own JSON field (see CardSettingFields).
type CardSetting int

const (
	CardSettingProvider CardSetting = iota
	CardSettingDimension
)

// allCardSettings lists every setting, in the order validation errors are reported.
var allCardSettings = []CardSetting{CardSettingProvider, CardSettingDimension}

// CardSpec holds a card's settings. Empty means not set.
type CardSpec struct {
	Provider  string
	Dimension string
}

func (s CardSpec) value(setting CardSetting) string {
	switch setting {
	case CardSettingProvider:
		return s.Provider
	case CardSettingDimension:
		return s.Dimension
	}
	return ""
}

// CardQuery is what a CardStrategy needs to build one card.
type CardQuery struct {
	CustomerID int64
	StartDate  string
	EndDate    string
	Spec       CardSpec
}

// CardStrategy is one overview card type. Adding a card type means writing one
// CardStrategy and registering it in NewCardStrategyRegistry's caller.
type CardStrategy interface {
	Type() models.OverviewCardType
	// RequiredSettings lists the settings the card needs; every other setting must be empty.
	RequiredSettings() []CardSetting
	// Build computes the card's data for the query's date range.
	Build(ctx context.Context, q CardQuery) (dtos.CostOverviewCardResponse, error)
}

// CardStrategyRegistry looks up the CardStrategy for a card type.
type CardStrategyRegistry struct {
	strategies map[models.OverviewCardType]CardStrategy
	types      []string
}

func NewCardStrategyRegistry(strategies ...CardStrategy) *CardStrategyRegistry {
	r := &CardStrategyRegistry{strategies: make(map[models.OverviewCardType]CardStrategy, len(strategies))}
	for _, s := range strategies {
		if _, dup := r.strategies[s.Type()]; dup {
			panic(fmt.Sprintf("card strategy %q registered twice", s.Type()))
		}
		r.strategies[s.Type()] = s
		r.types = append(r.types, string(s.Type()))
	}
	return r
}

func (r *CardStrategyRegistry) Get(cardType models.OverviewCardType) (CardStrategy, bool) {
	s, ok := r.strategies[cardType]
	return s, ok
}

// ValidateType returns an error for an unknown, non-empty card type; field is the
// request field holding it. An empty type is left to the `required` struct tag.
func (r *CardStrategyRegistry) ValidateType(field string, cardType models.OverviewCardType) []apperr.FieldError {
	if cardType == "" {
		return nil
	}
	if _, ok := r.strategies[cardType]; ok {
		return nil
	}
	return []apperr.FieldError{apperr.Field(field, fmt.Sprintf("%s must be one of: %s", field, strings.Join(r.types, " ")))}
}

// CardSettingFields maps each setting to its JSON field name in one request.
type CardSettingFields map[CardSetting]string

// ValidateCardSettings reports required settings that are missing and, when
// rejectUnused is set, settings that don't apply to the card type. fieldPrefix is
// prepended to the reported field (e.g. "cards[2].") but not to the message.
func ValidateCardSettings(strategy CardStrategy, spec CardSpec, fields CardSettingFields, fieldPrefix string, rejectUnused bool) []apperr.FieldError {
	required := make(map[CardSetting]bool)
	var errs []apperr.FieldError
	for _, setting := range strategy.RequiredSettings() {
		required[setting] = true
		if spec.value(setting) == "" {
			errs = append(errs, apperr.Field(fieldPrefix+fields[setting],
				fmt.Sprintf("%s is required for %s cards", fields[setting], strategy.Type())))
		}
	}
	if !rejectUnused {
		return errs
	}
	for _, setting := range allCardSettings {
		if !required[setting] && spec.value(setting) != "" {
			errs = append(errs, apperr.Field(fieldPrefix+fields[setting],
				fmt.Sprintf("%s must be empty for %s cards", fields[setting], strategy.Type())))
		}
	}
	return errs
}

// costOverviewCardSettingFields names card settings as CostOverviewRequest does.
var costOverviewCardSettingFields = CardSettingFields{
	CardSettingProvider:  "provider_name",
	CardSettingDimension: "dimension_name",
}

// CostOverviewCardSpec reads a cost-overview request card's settings.
func CostOverviewCardSpec(card dtos.CostOverviewCard) CardSpec {
	return CardSpec{Provider: card.ProviderName, Dimension: card.DimensionName}
}

// ValidateCostOverviewCards checks each requested card's type and settings. Unknown
// types are reported for all cards before any missing settings, like the struct tags did.
func (r *CardStrategyRegistry) ValidateCostOverviewCards(cards []dtos.CostOverviewCard) []apperr.FieldError {
	var errs []apperr.FieldError
	for _, card := range cards {
		errs = append(errs, r.ValidateType("CardType", models.OverviewCardType(card.CardType))...)
	}
	for i, card := range cards {
		strategy, ok := r.Get(models.OverviewCardType(card.CardType))
		if !ok {
			continue
		}
		errs = append(errs, ValidateCardSettings(strategy, CostOverviewCardSpec(card), costOverviewCardSettingFields, fmt.Sprintf("cards[%d].", i), false)...)
	}
	return errs
}
