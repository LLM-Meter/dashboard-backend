//go:build integration

package repository_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
	"github.com/jackc/pgx/v5"
)

func ptr[T any](v T) *T { return &v }

func TestSumCost(t *testing.T) {
	ctx := context.Background()
	c := newCustomer(t)

	today := time.Now().UTC().Truncate(24 * time.Hour)
	yesterday := today.AddDate(0, 0, -1)
	insertEvents(t, c.ID, []testEvent{
		{at: yesterday.Add(time.Hour), feature: "chat", cost: 1.5},
		{at: today.Add(time.Hour), feature: "chat", cost: 2},
		{at: today.Add(2 * time.Hour), feature: "search", cost: 4},
	})
	if err := repository.NewAggregationRepository(pool).AggregateCustomer(ctx, c.ID, nil); err != nil {
		t.Fatal(err)
	}

	queries := repository.NewCostQueryRepository(pool)
	start, end := yesterday.Format(time.DateOnly), today.Format(time.DateOnly)
	tests := []struct {
		name       string
		start, end string
		aggregator string
		value      *string
		want       float64
	}{
		{"unscoped equals provider total", start, end, "provider", nil, 7.5},
		{"unscoped today", end, end, "provider", nil, 6},
		{"scoped to feature=chat", start, end, "feature", ptr("chat"), 3.5},
		{"scoped to an unknown value", start, end, "feature", ptr("none"), 0},
		{"range without data", "2020-01-01", "2020-01-31", "provider", nil, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := queries.SumCost(ctx, c.ID, tt.start, tt.end, tt.aggregator, tt.value)
			if err != nil || got != tt.want {
				t.Fatalf("SumCost = %v, %v; want %v", got, err, tt.want)
			}
		})
	}
}

func TestAggregateCustomerHook(t *testing.T) {
	ctx := context.Background()
	c := newCustomer(t)
	today := time.Now().UTC().Truncate(24 * time.Hour)
	insertEvents(t, c.ID, []testEvent{
		{at: today.Add(time.Hour), feature: "chat", cost: 2},
		{at: today.Add(2 * time.Hour), feature: "search", cost: 4},
	})

	aggregations := repository.NewAggregationRepository(pool)
	hookErr := errors.New("listener failed")
	err := aggregations.AggregateCustomer(ctx, c.ID, func(pgx.Tx) error { return hookErr })
	if !errors.Is(err, hookErr) {
		t.Fatalf("failing hook: err = %v, want %v", err, hookErr)
	}
	sum := func() float64 {
		t.Helper()
		v, err := repository.NewCostQueryRepository(pool).SumCost(ctx, c.ID, today.Format(time.DateOnly), today.Format(time.DateOnly), "provider", nil)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if got := sum(); got != 0 {
		t.Fatalf("after rolled back aggregation cost = %v, want 0", got)
	}

	calls := 0
	hook := func(tx pgx.Tx) error {
		calls++
		_, err := tx.Exec(ctx, `SELECT 1`)
		return err
	}
	if err := aggregations.AggregateCustomer(ctx, c.ID, hook); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("hook calls = %d, want 1 (rolled back events are aggregated again)", calls)
	}
	if err := aggregations.AggregateCustomer(ctx, c.ID, hook); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("hook calls = %d after a run with nothing new, want 1", calls)
	}
	if got := sum(); got != 6 {
		t.Fatalf("cost = %v, want 6", got)
	}
}

func newRule(t *testing.T, customerID int64, period models.AlertPeriod, severity models.AlertSeverity) *models.AlertRule {
	t.Helper()
	r := &models.AlertRule{
		CustomerID: customerID,
		Name:       "Spend over $10",
		Type:       models.AlertRuleTypeSpendAmount,
		Severity:   severity,
		Period:     period,
		Settings:   models.AlertRuleSettings{Amount: ptr(10.0)},
		Enabled:    true,
	}
	if err := repository.NewAlertRuleRepository(pool).Create(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	return r
}

func newAlert(t *testing.T, rule *models.AlertRule, periodStart string) *models.Alert {
	t.Helper()
	a := &models.Alert{
		CustomerID: rule.CustomerID, RuleID: rule.ID, Title: rule.Name, Message: "Spent $12.00 this month, over the $10.00 limit.",
		Severity: rule.Severity, PeriodStart: periodStart, ObservedValue: 12, ThresholdValue: 10,
	}
	created, err := repository.NewAlertRepository(pool).CreateIfAbsent(context.Background(), a)
	if err != nil || !created {
		t.Fatalf("CreateIfAbsent = %v, %v", created, err)
	}
	return a
}

func TestAlertRuleRepository(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewAlertRuleRepository(pool)
	c := newCustomer(t)

	budget := &models.AlertRule{
		CustomerID: c.ID, Name: "80% of monthly budget", Type: models.AlertRuleTypeBudgetPercent,
		Severity: models.AlertSeverityCritical, Period: models.AlertPeriodMonth,
		Settings: models.AlertRuleSettings{BudgetAmount: ptr(1000.0), Percent: ptr(80.0), Dimension: "provider", Value: "openai"},
		Enabled:  true,
	}
	if err := repo.Create(ctx, budget); err != nil {
		t.Fatal(err)
	}
	if budget.ID == 0 || budget.CreatedAt.IsZero() || budget.UpdatedAt.IsZero() {
		t.Fatalf("Create did not fill ID/timestamps: %+v", budget)
	}
	spike := newRule(t, c.ID, models.AlertPeriodDay, models.AlertSeverityWarning)
	spike.Enabled = false
	if err := repo.Update(ctx, spike); err != nil {
		t.Fatal(err)
	}

	got, err := repo.Get(ctx, budget.ID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != budget.Name || got.Type != budget.Type || *got.Settings.BudgetAmount != 1000 || *got.Settings.Percent != 80 ||
		got.Settings.Amount != nil || got.Settings.Value != "openai" || got.HasOpenAlert || got.LastTriggeredAt != nil {
		t.Fatalf("Get = %+v", got)
	}

	all, err := repo.List(ctx, c.ID)
	if err != nil || len(all) != 2 || all[0].ID != budget.ID || all[1].ID != spike.ID {
		t.Fatalf("List = %+v, %v", all, err)
	}
	enabled, err := repo.ListEnabled(ctx, c.ID)
	if err != nil || len(enabled) != 1 || enabled[0].ID != budget.ID {
		t.Fatalf("ListEnabled = %+v, %v", enabled, err)
	}
	if n, err := repo.Count(ctx, c.ID); err != nil || n != 2 {
		t.Fatalf("Count = %d, %v", n, err)
	}

	alert := newAlert(t, budget, time.Now().UTC().Format("2006-01")+"-01")
	got, err = repo.Get(ctx, budget.ID, c.ID)
	if err != nil || !got.HasOpenAlert || got.LastTriggeredAt == nil || !got.LastTriggeredAt.Equal(alert.TriggeredAt) {
		t.Fatalf("after firing: Get = %+v, %v; want has_open_alert and last_triggered_at %v", got, err, alert.TriggeredAt)
	}
	if _, err := repository.NewAlertRepository(pool).Resolve(ctx, alert.ID, c.ID, models.AlertResolvedManual); err != nil {
		t.Fatal(err)
	}
	got, err = repo.Get(ctx, budget.ID, c.ID)
	if err != nil || got.HasOpenAlert || got.LastTriggeredAt == nil {
		t.Fatalf("after resolving: Get = %+v, %v", got, err)
	}

	budget.Name = "Renamed"
	budget.Type = models.AlertRuleTypeCostSpike
	if err := repo.Update(ctx, budget); err != nil {
		t.Fatal(err)
	}
	got, _ = repo.Get(ctx, budget.ID, c.ID)
	if got.Name != "Renamed" || got.Type != models.AlertRuleTypeBudgetPercent || !got.UpdatedAt.After(got.CreatedAt) {
		t.Fatalf("Update = %+v; want new name, unchanged type, bumped updated_at", got)
	}

	other := newCustomer(t)
	if _, err := repo.Get(ctx, budget.ID, other.ID); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("Get as another customer: err = %v, want ErrNotFound", err)
	}
	foreign := *budget
	foreign.CustomerID = other.ID
	if err := repo.Update(ctx, &foreign); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("Update as another customer: err = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, budget.ID, other.ID); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("Delete as another customer: err = %v, want ErrNotFound", err)
	}
	if n, _ := repo.Count(ctx, other.ID); n != 0 {
		t.Fatalf("other customer Count = %d, want 0", n)
	}

	if err := repo.Delete(ctx, budget.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, budget.ID, c.ID); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("second delete: err = %v, want ErrNotFound", err)
	}
	var alerts int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM llm_meter.alerts WHERE rule_id = $1`, budget.ID).Scan(&alerts); err != nil || alerts != 0 {
		t.Fatalf("alerts of deleted rule = %d, %v; want 0 (cascade)", alerts, err)
	}
}

func TestAlertRepository(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewAlertRepository(pool)
	c := newCustomer(t)
	rule := newRule(t, c.ID, models.AlertPeriodMonth, models.AlertSeverityCritical)

	a := &models.Alert{
		CustomerID: c.ID, RuleID: rule.ID, Title: rule.Name, Message: "m", Severity: rule.Severity,
		PeriodStart: "2026-11-01", ObservedValue: 12.5, ThresholdValue: 10,
	}
	if created, err := repo.CreateIfAbsent(ctx, a); err != nil || !created || a.ID == 0 || a.Status != models.AlertStatusOpen || a.TriggeredAt.IsZero() {
		t.Fatalf("first CreateIfAbsent = %v, %v; alert %+v", created, err, a)
	}
	dup := *a
	dup.ID = 0
	if created, err := repo.CreateIfAbsent(ctx, &dup); err != nil || created {
		t.Fatalf("same period again = %v, %v; want false, nil", created, err)
	}

	open, err := repo.ListOpenForRule(ctx, rule.ID)
	if err != nil || len(open) != 1 || open[0].ID != a.ID || open[0].PeriodStart != "2026-11-01" || open[0].ObservedValue != 12.5 {
		t.Fatalf("ListOpenForRule = %+v, %v", open, err)
	}

	other := newCustomer(t)
	if _, err := repo.Resolve(ctx, a.ID, other.ID, models.AlertResolvedManual); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("Resolve as another customer: err = %v, want ErrNotFound", err)
	}
	resolved, err := repo.Resolve(ctx, a.ID, c.ID, models.AlertResolvedManual)
	if err != nil || resolved.Status != models.AlertStatusResolved || resolved.ResolvedAt == nil ||
		resolved.ResolvedReason == nil || *resolved.ResolvedReason != models.AlertResolvedManual {
		t.Fatalf("Resolve = %+v, %v", resolved, err)
	}
	if _, err := repo.Resolve(ctx, a.ID, c.ID, models.AlertResolvedManual); !errors.Is(err, repository.ErrConflict) {
		t.Fatalf("second Resolve: err = %v, want ErrConflict", err)
	}
	if _, err := repo.Resolve(ctx, 1<<62, c.ID, models.AlertResolvedManual); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("Resolve unknown id: err = %v, want ErrNotFound", err)
	}

	newAlert(t, rule, "2026-10-01")
	newAlert(t, rule, "2026-09-01")
	if n, err := repo.ResolveOpenForRule(ctx, rule.ID, models.AlertResolvedRuleDisabled); err != nil || n != 2 {
		t.Fatalf("ResolveOpenForRule = %d, %v; want 2", n, err)
	}

	page, err := repo.List(ctx, c.ID, repository.AlertListFilter{Limit: 2})
	if err != nil || len(page) != 2 || page[0].ID <= page[1].ID {
		t.Fatalf("List page 1 = %+v, %v", page, err)
	}
	rest, err := repo.List(ctx, c.ID, repository.AlertListFilter{Limit: 2, BeforeID: &page[1].ID})
	if err != nil || len(rest) != 1 || rest[0].ID != a.ID {
		t.Fatalf("List page 2 = %+v, %v", rest, err)
	}
	openStatus := models.AlertStatusOpen
	if got, err := repo.List(ctx, c.ID, repository.AlertListFilter{Limit: 50, Status: &openStatus}); err != nil || len(got) != 0 {
		t.Fatalf("List open = %+v, %v; want none", got, err)
	}
	if got, err := repo.List(ctx, other.ID, repository.AlertListFilter{Limit: 50}); err != nil || len(got) != 0 {
		t.Fatalf("List as another customer = %+v, %v; want none", got, err)
	}
}

func TestResolveEndedPeriods(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewAlertRepository(pool)
	c := newCustomer(t)

	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	weekStart := today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	day := func(t time.Time) string { return t.Format(time.DateOnly) }

	dayRule := newRule(t, c.ID, models.AlertPeriodDay, models.AlertSeverityWarning)
	weekRule := newRule(t, c.ID, models.AlertPeriodWeek, models.AlertSeverityWarning)
	monthRule := newRule(t, c.ID, models.AlertPeriodMonth, models.AlertSeverityWarning)

	ended := []*models.Alert{
		newAlert(t, dayRule, day(today.AddDate(0, 0, -1))),
		newAlert(t, weekRule, day(weekStart.AddDate(0, 0, -7))),
		newAlert(t, monthRule, day(monthStart.AddDate(0, -1, 0))),
	}
	current := []*models.Alert{
		newAlert(t, dayRule, day(today)),
		newAlert(t, weekRule, day(weekStart)),
		newAlert(t, monthRule, day(monthStart)),
	}

	if n, err := repo.ResolveEndedPeriods(ctx, now); err != nil || n < 3 {
		t.Fatalf("ResolveEndedPeriods = %d, %v; want at least this customer's 3", n, err)
	}
	all, err := repo.List(ctx, c.ID, repository.AlertListFilter{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[int64]*models.Alert, len(all))
	for _, a := range all {
		byID[a.ID] = a
	}
	for _, a := range ended {
		got := byID[a.ID]
		if got.Status != models.AlertStatusResolved || got.ResolvedReason == nil || *got.ResolvedReason != models.AlertResolvedPeriodEnded {
			t.Errorf("alert for %s should be resolved period_ended: %+v", a.PeriodStart, got)
		}
	}
	for _, a := range current {
		if got := byID[a.ID]; got.Status != models.AlertStatusOpen {
			t.Errorf("alert for current period %s should stay open: %+v", a.PeriodStart, got)
		}
	}
}

func TestAlertSummary(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewAlertRepository(pool)
	c := newCustomer(t)

	critical := newRule(t, c.ID, models.AlertPeriodMonth, models.AlertSeverityCritical)
	warning := newRule(t, c.ID, models.AlertPeriodMonth, models.AlertSeverityWarning)
	newAlert(t, critical, "2026-11-01")
	newAlert(t, warning, "2026-11-01")
	resolved := newAlert(t, warning, "2026-10-01")
	if _, err := repo.Resolve(ctx, resolved.ID, c.ID, models.AlertResolvedManual); err != nil {
		t.Fatal(err)
	}
	old := newAlert(t, critical, "2026-09-01")
	if _, err := pool.Exec(ctx, `UPDATE llm_meter.alerts SET triggered_at = NOW() - INTERVAL '45 days' WHERE id = $1`, old.ID); err != nil {
		t.Fatal(err)
	}

	got, err := repo.Summary(ctx, c.ID, time.Now().UTC())
	want := repository.AlertSummary{OpenCount: 3, OpenCriticalCount: 2, TriggeredThisMonth: 3}
	if err != nil || got != want {
		t.Fatalf("Summary = %+v, %v; want %+v", got, err, want)
	}
	if got, _ := repo.Summary(ctx, newCustomer(t).ID, time.Now().UTC()); got != (repository.AlertSummary{}) {
		t.Fatalf("Summary for a customer without alerts = %+v", got)
	}
}

func TestSchemaRerunKeepsAlerts(t *testing.T) {
	ctx := context.Background()
	c := newCustomer(t)
	rule := newRule(t, c.ID, models.AlertPeriodMonth, models.AlertSeverityCritical)
	newAlert(t, rule, "2026-11-01")

	schema, err := os.ReadFile(filepath.Join("..", "migrations", "init_schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	for run := 0; run < 2; run++ {
		if _, err := pool.Exec(ctx, string(schema)); err != nil {
			t.Fatalf("init_schema.sql run %d: %v", run+1, err)
		}
	}
	got, err := repository.NewAlertRuleRepository(pool).Get(ctx, rule.ID, c.ID)
	if err != nil || !got.HasOpenAlert {
		t.Fatalf("rule after re-running the schema = %+v, %v; want it with its open alert", got, err)
	}
}
