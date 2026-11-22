package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/models"
)

const (
	maxSpikePercent = 10000.0
	baselineField   = "settings.baseline"
)

// spikeBaselines are the baselines a cost spike compares today with: the daily average
// of the given number of days before today.
var spikeBaselines = map[models.AlertBaseline]struct {
	days   int
	phrase func(baseline string) string
}{
	models.AlertBaselineDay:   {1, func(b string) string { return "above yesterday's cost of " + b }},
	models.AlertBaselineWeek:  {7, func(b string) string { return "above the 7-day daily average of " + b }},
	models.AlertBaselineMonth: {30, func(b string) string { return "above the 30-day daily average of " + b }},
}

// CostSpikeAlertStrategy fires when today's cost is a percentage above the rule's baseline.
type CostSpikeAlertStrategy struct {
	costs alertCostReader
}

func NewCostSpikeAlertStrategy(costs alertCostReader) *CostSpikeAlertStrategy {
	return &CostSpikeAlertStrategy{costs: costs}
}

func (*CostSpikeAlertStrategy) Type() models.AlertRuleType { return models.AlertRuleTypeCostSpike }

func (s *CostSpikeAlertStrategy) Validate(period models.AlertPeriod, settings models.AlertRuleSettings) (models.AlertPeriod, models.AlertRuleSettings, []apperr.FieldError) {
	typ := s.Type()
	var errs []apperr.FieldError
	switch period {
	case "", models.AlertPeriodDay:
		period = models.AlertPeriodDay
	default:
		errs = append(errs, apperr.Field("Period", "Period must be empty or day for cost_spike rules"))
	}
	errs = append(errs, validateRequiredAmount(typ, "settings.percent", settings.Percent, maxSpikePercent)...)

	const minDailyCostField = "settings.min_daily_cost"
	switch v := settings.MinDailyCost; {
	case v == nil:
		minDailyCost := defaultMinDailyCost
		settings.MinDailyCost = &minDailyCost
	case *v < 0:
		errs = append(errs, apperr.Field(minDailyCostField, minDailyCostField+" must be at least 0"))
	case *v > maxAlertAmount:
		errs = append(errs, atMost(minDailyCostField, maxAlertAmount))
	}

	settings.Baseline = models.AlertBaseline(strings.TrimSpace(string(settings.Baseline)))
	if settings.Baseline == "" {
		settings.Baseline = models.AlertBaselineWeek
	} else if _, ok := spikeBaselines[settings.Baseline]; !ok {
		errs = append(errs, apperr.Field(baselineField, baselineField+" must be one of: day week month"))
	}
	errs = append(errs, rejectUnusedSettings(typ, settings, "settings.percent", minDailyCostField, baselineField)...)
	return period, settings, errs
}

func (s *CostSpikeAlertStrategy) Evaluate(ctx context.Context, rule *models.AlertRule, now time.Time) (AlertEvaluation, error) {
	// Rules created before baselines were configurable have none stored and used the 7-day average.
	spec, ok := spikeBaselines[rule.Settings.Baseline]
	if !ok {
		spec = spikeBaselines[models.AlertBaselineWeek]
	}

	today := utcDate(now)
	name, value := spendScope(rule.Settings)
	todayCost, err := s.costs.SumCost(ctx, rule.CustomerID, dateString(today), dateString(today), name, value)
	if err != nil {
		return AlertEvaluation{}, err
	}
	baselineTotal, err := s.costs.SumCost(ctx, rule.CustomerID,
		dateString(today.AddDate(0, 0, -spec.days)), dateString(today.AddDate(0, 0, -1)), name, value)
	if err != nil {
		return AlertEvaluation{}, err
	}

	baseline := baselineTotal / float64(spec.days)
	percent := *rule.Settings.Percent
	minDailyCost := defaultMinDailyCost
	if rule.Settings.MinDailyCost != nil {
		minDailyCost = *rule.Settings.MinDailyCost
	}
	threshold := baseline * (1 + percent/100)

	ev := AlertEvaluation{
		PeriodStart: dateString(today),
		Triggered:   baseline > 0 && todayCost >= minDailyCost && todayCost >= threshold,
		Observed:    todayCost,
		Threshold:   threshold,
	}
	if ev.Triggered {
		ev.Message = fmt.Sprintf("Today's cost %s is %.0f%% %s.",
			formatUSD(todayCost), (todayCost/baseline-1)*100, spec.phrase(formatUSD(baseline))) + scopeSuffix(rule.Settings)
	}
	return ev, nil
}
