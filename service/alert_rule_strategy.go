package service

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/models"
)

// alertCostReader is the part of repository.CostQueryRepository alert rules need.
type alertCostReader interface {
	SumCost(ctx context.Context, customerID int64, startDate, endDate, aggregatorName string, aggregatorValue *string) (float64, error)
}

// AlertEvaluation is the result of checking one rule at one moment.
type AlertEvaluation struct {
	PeriodStart string // YYYY-MM-DD
	Triggered   bool
	Observed    float64
	Threshold   float64
	Message     string // set when Triggered
}

// AlertRuleStrategy implements one rule type. Adding a rule type means writing one
// AlertRuleStrategy, registering it in main.go and adding it to the alert_rules type CHECK.
type AlertRuleStrategy interface {
	Type() models.AlertRuleType
	// Validate checks the type-specific period and settings and returns them normalized
	// (defaults filled). Scope (dimension/value) is validated by the service, not here.
	Validate(period models.AlertPeriod, s models.AlertRuleSettings) (models.AlertPeriod, models.AlertRuleSettings, []apperr.FieldError)
	Evaluate(ctx context.Context, rule *models.AlertRule, now time.Time) (AlertEvaluation, error)
}

// AlertRuleStrategyRegistry looks up the AlertRuleStrategy for a rule type.
type AlertRuleStrategyRegistry struct {
	strategies map[models.AlertRuleType]AlertRuleStrategy
	types      []string
}

func NewAlertRuleStrategyRegistry(strategies ...AlertRuleStrategy) *AlertRuleStrategyRegistry {
	r := &AlertRuleStrategyRegistry{strategies: make(map[models.AlertRuleType]AlertRuleStrategy, len(strategies))}
	for _, s := range strategies {
		if _, dup := r.strategies[s.Type()]; dup {
			panic(fmt.Sprintf("alert rule strategy %s registered twice", s.Type()))
		}
		r.strategies[s.Type()] = s
		r.types = append(r.types, string(s.Type()))
	}
	return r
}

func (r *AlertRuleStrategyRegistry) Get(t models.AlertRuleType) (AlertRuleStrategy, bool) {
	s, ok := r.strategies[t]
	return s, ok
}

// TypeNames lists the registered rule types in registration order.
func (r *AlertRuleStrategyRegistry) TypeNames() []string {
	return r.types
}

const (
	maxAlertAmount       = 1_000_000_000.0
	defaultMinDailyCost  = 1.0
	maxAlertRules        = 50
	maxScopeDimensionLen = 64
	maxScopeValueLen     = 256
)

// periodStart returns UTC midnight of the first day of p's period containing now.
// Weeks start on Monday, as Postgres' date_trunc('week') does.
func periodStart(p models.AlertPeriod, now time.Time) time.Time {
	d := utcDate(now)
	switch p {
	case models.AlertPeriodWeek:
		return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
	case models.AlertPeriodMonth:
		return time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	return d
}

func utcDate(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func dateString(t time.Time) string {
	return t.Format(time.DateOnly)
}

// spendScope picks the daily_cost_aggregations rows that sum to the rule's spend. Every
// event is counted once per tag, so unscoped spend sums the provider rows only.
func spendScope(s models.AlertRuleSettings) (aggregatorName string, value *string) {
	if s.Dimension == "" {
		return totalCostAggregatorName, nil
	}
	v := s.Value
	return s.Dimension, &v
}

func formatUSD(v float64) string {
	return fmt.Sprintf("$%.2f", v)
}

func scopeSuffix(s models.AlertRuleSettings) string {
	if s.Dimension == "" {
		return ""
	}
	return fmt.Sprintf(" Scope: %s = %s.", s.Dimension, s.Value)
}

func periodAdjective(p models.AlertPeriod) string {
	switch p {
	case models.AlertPeriodWeek:
		return "weekly"
	case models.AlertPeriodMonth:
		return "monthly"
	}
	return "daily"
}

func periodPhrase(p models.AlertPeriod) string {
	switch p {
	case models.AlertPeriodWeek:
		return "this week"
	case models.AlertPeriodMonth:
		return "this month"
	}
	return "today"
}

// periodSpend sums the rule's spend from the start of its current period through today.
func periodSpend(ctx context.Context, costs alertCostReader, rule *models.AlertRule, now time.Time) (time.Time, float64, error) {
	start := periodStart(rule.Period, now)
	name, value := spendScope(rule.Settings)
	spent, err := costs.SumCost(ctx, rule.CustomerID, dateString(start), dateString(utcDate(now)), name, value)
	return start, spent, err
}

// alertAmountSettings are the numeric settings, in the order validation errors list them.
var alertAmountSettings = []struct {
	field string
	value func(models.AlertRuleSettings) *float64
}{
	{"settings.budget_amount", func(s models.AlertRuleSettings) *float64 { return s.BudgetAmount }},
	{"settings.percent", func(s models.AlertRuleSettings) *float64 { return s.Percent }},
	{"settings.amount", func(s models.AlertRuleSettings) *float64 { return s.Amount }},
	{"settings.min_daily_cost", func(s models.AlertRuleSettings) *float64 { return s.MinDailyCost }},
}

// validateRequiredAmount checks a setting that must be present, above 0 and at most max.
func validateRequiredAmount(typ models.AlertRuleType, field string, v *float64, max float64) []apperr.FieldError {
	switch {
	case v == nil:
		return []apperr.FieldError{apperr.Field(field, fmt.Sprintf("%s is required for %s rules", field, typ))}
	case *v <= 0:
		return []apperr.FieldError{apperr.Field(field, field+" must be greater than 0")}
	case *v > max:
		return []apperr.FieldError{atMost(field, max)}
	}
	return nil
}

func atMost(field string, max float64) apperr.FieldError {
	return apperr.Field(field, field+" must be at most "+strconv.FormatFloat(max, 'f', -1, 64))
}

// rejectUnusedSettings reports type-specific settings that are set but not among used.
func rejectUnusedSettings(typ models.AlertRuleType, s models.AlertRuleSettings, used ...string) []apperr.FieldError {
	var errs []apperr.FieldError
	unused := func(field string) {
		errs = append(errs, apperr.Field(field, fmt.Sprintf("%s must be empty for %s rules", field, typ)))
	}
	for _, setting := range alertAmountSettings {
		if setting.value(s) == nil || slices.Contains(used, setting.field) {
			continue
		}
		unused(setting.field)
	}
	if s.Baseline != "" && !slices.Contains(used, baselineField) {
		unused(baselineField)
	}
	return errs
}

// validateSpendPeriod checks the period of rules that sum spend over a day, week or month.
func validateSpendPeriod(typ models.AlertRuleType, p models.AlertPeriod) []apperr.FieldError {
	switch p {
	case models.AlertPeriodDay, models.AlertPeriodWeek, models.AlertPeriodMonth:
		return nil
	case "":
		return []apperr.FieldError{apperr.Field("Period", fmt.Sprintf("Period is required for %s rules", typ))}
	}
	return []apperr.FieldError{apperr.Field("Period", "Period must be one of: day week month")}
}
