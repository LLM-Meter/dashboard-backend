package service

import (
	"context"
	"fmt"
	"time"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/models"
)

const maxBudgetPercent = 1000.0

// BudgetPercentAlertStrategy fires when the period's spend reaches a percentage of a budget.
type BudgetPercentAlertStrategy struct {
	costs alertCostReader
}

func NewBudgetPercentAlertStrategy(costs alertCostReader) *BudgetPercentAlertStrategy {
	return &BudgetPercentAlertStrategy{costs: costs}
}

func (*BudgetPercentAlertStrategy) Type() models.AlertRuleType {
	return models.AlertRuleTypeBudgetPercent
}

func (s *BudgetPercentAlertStrategy) Validate(period models.AlertPeriod, settings models.AlertRuleSettings) (models.AlertPeriod, models.AlertRuleSettings, []apperr.FieldError) {
	typ := s.Type()
	errs := validateSpendPeriod(typ, period)
	errs = append(errs, validateRequiredAmount(typ, "settings.budget_amount", settings.BudgetAmount, maxAlertAmount)...)
	errs = append(errs, validateRequiredAmount(typ, "settings.percent", settings.Percent, maxBudgetPercent)...)
	errs = append(errs, rejectUnusedSettings(typ, settings, "settings.budget_amount", "settings.percent")...)
	return period, settings, errs
}

func (s *BudgetPercentAlertStrategy) Evaluate(ctx context.Context, rule *models.AlertRule, now time.Time) (AlertEvaluation, error) {
	start, spent, err := periodSpend(ctx, s.costs, rule, now)
	if err != nil {
		return AlertEvaluation{}, err
	}
	budget, percent := *rule.Settings.BudgetAmount, *rule.Settings.Percent
	threshold := budget * percent / 100

	ev := AlertEvaluation{
		PeriodStart: dateString(start),
		Triggered:   spent >= threshold,
		Observed:    spent,
		Threshold:   threshold,
	}
	if ev.Triggered {
		ev.Message = fmt.Sprintf("Spent %s of %s %s budget (%.0f%%).",
			formatUSD(spent), formatUSD(budget), periodAdjective(rule.Period), spent/budget*100) + scopeSuffix(rule.Settings)
	}
	return ev, nil
}
