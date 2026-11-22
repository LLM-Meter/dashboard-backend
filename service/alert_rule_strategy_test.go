package service

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/models"
)

func f64(v float64) *float64 { return &v }

type sumCostCall struct {
	customerID       int64
	start, end, name string
	value            *string
}

// fakeCostReader records SumCost calls and returns sums keyed by "start..end".
type fakeCostReader struct {
	sums  map[string]float64
	calls []sumCostCall
}

func (f *fakeCostReader) SumCost(_ context.Context, customerID int64, start, end, name string, value *string) (float64, error) {
	f.calls = append(f.calls, sumCostCall{customerID, start, end, name, value})
	return f.sums[start+".."+end], nil
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestAlertRuleStrategyRegistry(t *testing.T) {
	r := NewAlertRuleStrategyRegistry(NewBudgetPercentAlertStrategy(nil), NewSpendAmountAlertStrategy(nil), NewCostSpikeAlertStrategy(nil))
	if got := r.TypeNames(); !reflect.DeepEqual(got, []string{"budget_percent", "spend_amount", "cost_spike"}) {
		t.Fatalf("TypeNames = %v", got)
	}
	if _, ok := r.Get("forecast"); ok {
		t.Fatal("Get(forecast) found a strategy")
	}

	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for duplicate alert rule strategy")
		}
	}()
	NewAlertRuleStrategyRegistry(NewSpendAmountAlertStrategy(nil), NewSpendAmountAlertStrategy(nil))
}

func TestAlertRuleStrategyValidate(t *testing.T) {
	budget := NewBudgetPercentAlertStrategy(nil)
	spend := NewSpendAmountAlertStrategy(nil)
	spike := NewCostSpikeAlertStrategy(nil)
	tests := []struct {
		name         string
		strategy     AlertRuleStrategy
		period       models.AlertPeriod
		settings     models.AlertRuleSettings
		wantErrs     []apperr.FieldError
		wantPeriod   models.AlertPeriod
		wantSettings models.AlertRuleSettings
	}{
		{
			name:         "budget ok",
			strategy:     budget,
			period:       "month",
			settings:     models.AlertRuleSettings{BudgetAmount: f64(1000), Percent: f64(80)},
			wantPeriod:   "month",
			wantSettings: models.AlertRuleSettings{BudgetAmount: f64(1000), Percent: f64(80)},
		},
		{
			name:     "budget missing everything",
			strategy: budget,
			wantErrs: []apperr.FieldError{
				{Field: "Period", Message: "Period is required for budget_percent rules"},
				{Field: "settings.budget_amount", Message: "settings.budget_amount is required for budget_percent rules"},
				{Field: "settings.percent", Message: "settings.percent is required for budget_percent rules"},
			},
		},
		{
			name:     "budget non-positive, unused settings and bad period",
			strategy: budget,
			period:   "year",
			settings: models.AlertRuleSettings{BudgetAmount: f64(0), Percent: f64(-5), Amount: f64(1), MinDailyCost: f64(1)},
			wantErrs: []apperr.FieldError{
				{Field: "Period", Message: "Period must be one of: day week month"},
				{Field: "settings.budget_amount", Message: "settings.budget_amount must be greater than 0"},
				{Field: "settings.percent", Message: "settings.percent must be greater than 0"},
				{Field: "settings.amount", Message: "settings.amount must be empty for budget_percent rules"},
				{Field: "settings.min_daily_cost", Message: "settings.min_daily_cost must be empty for budget_percent rules"},
			},
		},
		{
			name:     "budget above max",
			strategy: budget,
			period:   "week",
			settings: models.AlertRuleSettings{BudgetAmount: f64(1e9 + 1), Percent: f64(1000.5)},
			wantErrs: []apperr.FieldError{
				{Field: "settings.budget_amount", Message: "settings.budget_amount must be at most 1000000000"},
				{Field: "settings.percent", Message: "settings.percent must be at most 1000"},
			},
		},
		{
			name:     "spend missing amount with unused percent",
			strategy: spend,
			settings: models.AlertRuleSettings{Percent: f64(5)},
			wantErrs: []apperr.FieldError{
				{Field: "Period", Message: "Period is required for spend_amount rules"},
				{Field: "settings.amount", Message: "settings.amount is required for spend_amount rules"},
				{Field: "settings.percent", Message: "settings.percent must be empty for spend_amount rules"},
			},
		},
		{
			name:     "spend amount above max",
			strategy: spend,
			period:   "day",
			settings: models.AlertRuleSettings{Amount: f64(2e9), BudgetAmount: f64(1)},
			wantErrs: []apperr.FieldError{
				{Field: "settings.amount", Message: "settings.amount must be at most 1000000000"},
				{Field: "settings.budget_amount", Message: "settings.budget_amount must be empty for spend_amount rules"},
			},
		},
		{
			name:     "spend with a baseline",
			strategy: spend,
			period:   "day",
			settings: models.AlertRuleSettings{Amount: f64(10), Baseline: "week"},
			wantErrs: []apperr.FieldError{
				{Field: "settings.baseline", Message: "settings.baseline must be empty for spend_amount rules"},
			},
		},
		{
			name:     "budget with a baseline",
			strategy: budget,
			period:   "month",
			settings: models.AlertRuleSettings{BudgetAmount: f64(10), Percent: f64(50), Baseline: "day"},
			wantErrs: []apperr.FieldError{
				{Field: "settings.baseline", Message: "settings.baseline must be empty for budget_percent rules"},
			},
		},
		{
			name:         "spike period empty becomes day, min_daily_cost defaults to 1 and baseline to week",
			strategy:     spike,
			settings:     models.AlertRuleSettings{Percent: f64(35), Dimension: "provider", Value: "openai"},
			wantPeriod:   "day",
			wantSettings: models.AlertRuleSettings{Percent: f64(35), MinDailyCost: f64(1), Baseline: "week", Dimension: "provider", Value: "openai"},
		},
		{
			name:         "spike keeps day, an explicit zero min_daily_cost and a trimmed baseline",
			strategy:     spike,
			period:       "day",
			settings:     models.AlertRuleSettings{Percent: f64(10000), MinDailyCost: f64(0), Baseline: " month "},
			wantPeriod:   "day",
			wantSettings: models.AlertRuleSettings{Percent: f64(10000), MinDailyCost: f64(0), Baseline: "month"},
		},
		{
			name:         "spike baseline day",
			strategy:     spike,
			settings:     models.AlertRuleSettings{Percent: f64(50), Baseline: "day"},
			wantPeriod:   "day",
			wantSettings: models.AlertRuleSettings{Percent: f64(50), MinDailyCost: f64(1), Baseline: "day"},
		},
		{
			name:     "spike week, negative min, bad baseline, unused settings",
			strategy: spike,
			period:   "week",
			settings: models.AlertRuleSettings{MinDailyCost: f64(-1), Baseline: "year", BudgetAmount: f64(1), Amount: f64(2)},
			wantErrs: []apperr.FieldError{
				{Field: "Period", Message: "Period must be empty or day for cost_spike rules"},
				{Field: "settings.percent", Message: "settings.percent is required for cost_spike rules"},
				{Field: "settings.min_daily_cost", Message: "settings.min_daily_cost must be at least 0"},
				{Field: "settings.baseline", Message: "settings.baseline must be one of: day week month"},
				{Field: "settings.budget_amount", Message: "settings.budget_amount must be empty for cost_spike rules"},
				{Field: "settings.amount", Message: "settings.amount must be empty for cost_spike rules"},
			},
		},
		{
			name:     "spike above max",
			strategy: spike,
			settings: models.AlertRuleSettings{Percent: f64(10001), MinDailyCost: f64(1e10)},
			wantErrs: []apperr.FieldError{
				{Field: "settings.percent", Message: "settings.percent must be at most 10000"},
				{Field: "settings.min_daily_cost", Message: "settings.min_daily_cost must be at most 1000000000"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			period, settings, errs := tt.strategy.Validate(tt.period, tt.settings)
			if !reflect.DeepEqual(errs, tt.wantErrs) {
				t.Fatalf("errors = %v, want %v", errs, tt.wantErrs)
			}
			if tt.wantErrs != nil {
				return
			}
			if period != tt.wantPeriod || !reflect.DeepEqual(settings, tt.wantSettings) {
				t.Fatalf("got (%s, %+v), want (%s, %+v)", period, settings, tt.wantPeriod, tt.wantSettings)
			}
		})
	}
}

func TestPeriodStart(t *testing.T) {
	sunday := mustTime(t, "2026-11-22T13:40:00Z")
	monday := mustTime(t, "2026-11-16T00:00:00Z")
	tests := []struct {
		period models.AlertPeriod
		now    time.Time
		want   string
	}{
		{models.AlertPeriodDay, sunday, "2026-11-22"},
		{models.AlertPeriodWeek, sunday, "2026-11-16"},
		{models.AlertPeriodMonth, sunday, "2026-11-01"},
		{models.AlertPeriodWeek, monday, "2026-11-16"},
		{models.AlertPeriodDay, mustTime(t, "2026-11-22T23:30:00-05:00"), "2026-11-23"},
	}
	for _, tt := range tests {
		got := periodStart(tt.period, tt.now)
		if dateString(got) != tt.want || got.Location() != time.UTC || got.Hour() != 0 {
			t.Errorf("periodStart(%s, %s) = %s, want %s UTC midnight", tt.period, tt.now, got, tt.want)
		}
	}
}

func TestBudgetPercentEvaluate(t *testing.T) {
	ctx := context.Background()
	now := mustTime(t, "2026-11-22T13:40:00Z")
	rule := &models.AlertRule{
		CustomerID: 3, Type: models.AlertRuleTypeBudgetPercent, Period: models.AlertPeriodMonth,
		Settings: models.AlertRuleSettings{BudgetAmount: f64(1000), Percent: f64(80)},
	}

	costs := &fakeCostReader{sums: map[string]float64{"2026-11-01..2026-11-22": 799.99}}
	ev, err := NewBudgetPercentAlertStrategy(costs).Evaluate(ctx, rule, now)
	if err != nil || ev.Triggered || ev.Observed != 799.99 || ev.Threshold != 800 || ev.PeriodStart != "2026-11-01" {
		t.Fatalf("799.99 of 800: %+v, %v; want not triggered", ev, err)
	}
	if want := (sumCostCall{3, "2026-11-01", "2026-11-22", "provider", nil}); !reflect.DeepEqual(costs.calls, []sumCostCall{want}) {
		t.Fatalf("unscoped SumCost calls = %+v, want %+v", costs.calls, want)
	}

	costs.sums["2026-11-01..2026-11-22"] = 812.4
	ev, _ = NewBudgetPercentAlertStrategy(costs).Evaluate(ctx, rule, now)
	if !ev.Triggered || ev.Message != "Spent $812.40 of $1000.00 monthly budget (81%)." {
		t.Fatalf("812.40 of 800: %+v", ev)
	}

	costs.sums["2026-11-01..2026-11-22"] = 800
	if ev, _ := NewBudgetPercentAlertStrategy(costs).Evaluate(ctx, rule, now); !ev.Triggered {
		t.Fatalf("exactly at threshold: %+v, want triggered", ev)
	}

	scoped := *rule
	scoped.Period = models.AlertPeriodWeek
	scoped.Settings.Dimension, scoped.Settings.Value = "feature", "search"
	costs = &fakeCostReader{sums: map[string]float64{"2026-11-16..2026-11-22": 900}}
	ev, _ = NewBudgetPercentAlertStrategy(costs).Evaluate(ctx, &scoped, now)
	call := costs.calls[0]
	if call.name != "feature" || call.value == nil || *call.value != "search" || call.start != "2026-11-16" {
		t.Fatalf("scoped SumCost call = %+v, want feature=search from 2026-11-16", call)
	}
	if ev.Message != "Spent $900.00 of $1000.00 weekly budget (90%). Scope: feature = search." {
		t.Fatalf("scoped message = %q", ev.Message)
	}
}

func TestSpendAmountEvaluate(t *testing.T) {
	ctx := context.Background()
	now := mustTime(t, "2026-11-22T13:40:00Z")
	rule := &models.AlertRule{
		CustomerID: 3, Type: models.AlertRuleTypeSpendAmount, Period: models.AlertPeriodWeek,
		Settings: models.AlertRuleSettings{Amount: f64(500)},
	}

	costs := &fakeCostReader{sums: map[string]float64{"2026-11-16..2026-11-22": 500}}
	ev, err := NewSpendAmountAlertStrategy(costs).Evaluate(ctx, rule, now)
	if err != nil || !ev.Triggered || ev.Threshold != 500 || ev.PeriodStart != "2026-11-16" {
		t.Fatalf("at threshold: %+v, %v; want triggered", ev, err)
	}

	costs.sums["2026-11-16..2026-11-22"] = 512.1
	ev, _ = NewSpendAmountAlertStrategy(costs).Evaluate(ctx, rule, now)
	if ev.Message != "Spent $512.10 this week, over the $500.00 limit." {
		t.Fatalf("message = %q", ev.Message)
	}

	costs.sums["2026-11-16..2026-11-22"] = 499.99
	if ev, _ := NewSpendAmountAlertStrategy(costs).Evaluate(ctx, rule, now); ev.Triggered {
		t.Fatalf("below threshold: %+v", ev)
	}
}

func TestCostSpikeEvaluate(t *testing.T) {
	ctx := context.Background()
	now := mustTime(t, "2026-11-22T13:40:00Z")
	const today, baseline = "2026-11-22..2026-11-22", "2026-11-15..2026-11-21"
	rule := &models.AlertRule{
		CustomerID: 3, Type: models.AlertRuleTypeCostSpike, Period: models.AlertPeriodDay,
		Settings: models.AlertRuleSettings{Percent: f64(35), MinDailyCost: f64(1)},
	}
	evaluate := func(sums map[string]float64) (AlertEvaluation, *fakeCostReader) {
		t.Helper()
		costs := &fakeCostReader{sums: sums}
		ev, err := NewCostSpikeAlertStrategy(costs).Evaluate(ctx, rule, now)
		if err != nil {
			t.Fatal(err)
		}
		return ev, costs
	}

	ev, costs := evaluate(map[string]float64{today: 85.2, baseline: 420})
	if !ev.Triggered || ev.Observed != 85.2 || ev.Threshold != 81 || ev.PeriodStart != "2026-11-22" {
		t.Fatalf("spike: %+v, want triggered with threshold 60*1.35", ev)
	}
	if ev.Message != "Today's cost $85.20 is 42% above the 7-day daily average of $60.00." {
		t.Fatalf("message = %q", ev.Message)
	}
	if len(costs.calls) != 2 || costs.calls[1].start != "2026-11-15" || costs.calls[1].end != "2026-11-21" {
		t.Fatalf("SumCost calls = %+v, want baseline over 2026-11-15..2026-11-21", costs.calls)
	}

	if ev, _ := evaluate(map[string]float64{today: 50}); ev.Triggered {
		t.Fatalf("baseline 0: %+v, want not triggered", ev)
	}
	if ev, _ := evaluate(map[string]float64{today: 80, baseline: 420}); ev.Triggered {
		t.Fatalf("below threshold: %+v", ev)
	}

	rule.Settings.MinDailyCost = f64(100)
	if ev, _ := evaluate(map[string]float64{today: 85.2, baseline: 420}); ev.Triggered {
		t.Fatalf("today below min_daily_cost: %+v, want not triggered", ev)
	}
}

func TestCostSpikeEvaluateBaselines(t *testing.T) {
	ctx := context.Background()
	now := mustTime(t, "2026-11-22T13:40:00Z")
	const today = "2026-11-22..2026-11-22"
	tests := []struct {
		baseline    models.AlertBaseline
		start       string
		total       float64
		wantMessage string
	}{
		{"day", "2026-11-21", 60, "Today's cost $85.20 is 42% above yesterday's cost of $60.00."},
		{"week", "2026-11-15", 420, "Today's cost $85.20 is 42% above the 7-day daily average of $60.00."},
		{"month", "2026-10-23", 1800, "Today's cost $85.20 is 42% above the 30-day daily average of $60.00."},
		{"", "2026-11-15", 420, "Today's cost $85.20 is 42% above the 7-day daily average of $60.00."},
	}
	for _, tt := range tests {
		t.Run("baseline "+string(tt.baseline), func(t *testing.T) {
			rule := &models.AlertRule{
				CustomerID: 3, Type: models.AlertRuleTypeCostSpike, Period: models.AlertPeriodDay,
				Settings: models.AlertRuleSettings{Percent: f64(35), MinDailyCost: f64(1), Baseline: tt.baseline},
			}
			costs := &fakeCostReader{sums: map[string]float64{today: 85.2, tt.start + "..2026-11-21": tt.total}}
			ev, err := NewCostSpikeAlertStrategy(costs).Evaluate(ctx, rule, now)
			if err != nil {
				t.Fatal(err)
			}
			if len(costs.calls) != 2 || costs.calls[1].start != tt.start || costs.calls[1].end != "2026-11-21" {
				t.Fatalf("SumCost calls = %+v, want baseline over %s..2026-11-21", costs.calls, tt.start)
			}
			if !ev.Triggered || ev.Threshold != 81 || ev.Message != tt.wantMessage {
				t.Fatalf("got %+v, want triggered at 81 with %q", ev, tt.wantMessage)
			}
		})
	}
}
