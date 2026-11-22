package service

import (
	"context"
	"fmt"
	"time"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/models"
)

// SpendAmountAlertStrategy fires when the period's spend reaches a fixed amount.
type SpendAmountAlertStrategy struct {
	costs alertCostReader
}

func NewSpendAmountAlertStrategy(costs alertCostReader) *SpendAmountAlertStrategy {
	return &SpendAmountAlertStrategy{costs: costs}
}

func (*SpendAmountAlertStrategy) Type() models.AlertRuleType { return models.AlertRuleTypeSpendAmount }

func (s *SpendAmountAlertStrategy) Validate(period models.AlertPeriod, settings models.AlertRuleSettings) (models.AlertPeriod, models.AlertRuleSettings, []apperr.FieldError) {
	typ := s.Type()
	errs := validateSpendPeriod(typ, period)
	errs = append(errs, validateRequiredAmount(typ, "settings.amount", settings.Amount, maxAlertAmount)...)
	errs = append(errs, rejectUnusedSettings(typ, settings, "settings.amount")...)
	return period, settings, errs
}

func (s *SpendAmountAlertStrategy) Evaluate(ctx context.Context, rule *models.AlertRule, now time.Time) (AlertEvaluation, error) {
	start, spent, err := periodSpend(ctx, s.costs, rule, now)
	if err != nil {
		return AlertEvaluation{}, err
	}
	amount := *rule.Settings.Amount

	ev := AlertEvaluation{
		PeriodStart: dateString(start),
		Triggered:   spent >= amount,
		Observed:    spent,
		Threshold:   amount,
	}
	if ev.Triggered {
		ev.Message = fmt.Sprintf("Spent %s %s, over the %s limit.",
			formatUSD(spent), periodPhrase(rule.Period), formatUSD(amount)) + scopeSuffix(rule.Settings)
	}
	return ev, nil
}
