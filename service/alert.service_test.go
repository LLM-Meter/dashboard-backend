package service

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

type fakeAlertRuleRepo struct {
	rules  map[int64]*models.AlertRule
	nextID int64
	alerts *fakeAlertRepo
}

func (f *fakeAlertRuleRepo) Create(_ context.Context, r *models.AlertRule) error {
	f.nextID++
	r.ID = f.nextID
	stored := *r
	f.rules[r.ID] = &stored
	return nil
}

func (f *fakeAlertRuleRepo) List(_ context.Context, customerID int64) ([]*models.AlertRule, error) {
	var out []*models.AlertRule
	for id := int64(1); id <= f.nextID; id++ {
		if r, ok := f.rules[id]; ok && r.CustomerID == customerID {
			out = append(out, f.withComputed(r))
		}
	}
	return out, nil
}

func (f *fakeAlertRuleRepo) ListEnabled(ctx context.Context, customerID int64) ([]*models.AlertRule, error) {
	all, _ := f.List(ctx, customerID)
	var out []*models.AlertRule
	for _, r := range all {
		if r.Enabled {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeAlertRuleRepo) Get(_ context.Context, id, customerID int64) (*models.AlertRule, error) {
	r, ok := f.rules[id]
	if !ok || r.CustomerID != customerID {
		return nil, repository.ErrNotFound
	}
	return f.withComputed(r), nil
}

func (f *fakeAlertRuleRepo) withComputed(r *models.AlertRule) *models.AlertRule {
	c := *r
	for _, a := range f.alerts.alerts {
		if a.RuleID == r.ID && a.Status == models.AlertStatusOpen {
			c.HasOpenAlert = true
		}
	}
	return &c
}

func (f *fakeAlertRuleRepo) Update(_ context.Context, r *models.AlertRule) error {
	existing, ok := f.rules[r.ID]
	if !ok || existing.CustomerID != r.CustomerID {
		return repository.ErrNotFound
	}
	stored := *r
	stored.Type = existing.Type
	f.rules[r.ID] = &stored
	return nil
}

func (f *fakeAlertRuleRepo) Delete(_ context.Context, id, customerID int64) error {
	if r, ok := f.rules[id]; !ok || r.CustomerID != customerID {
		return repository.ErrNotFound
	}
	delete(f.rules, id)
	return nil
}

func (f *fakeAlertRuleRepo) Count(ctx context.Context, customerID int64) (int, error) {
	all, _ := f.List(ctx, customerID)
	return len(all), nil
}

type resolveForRuleCall struct {
	ruleID int64
	reason models.AlertResolvedReason
}

type fakeAlertRepo struct {
	repository.AlertRepository
	alerts          []*models.Alert
	resolvedForRule []resolveForRuleCall
}

func (f *fakeAlertRepo) CreateIfAbsent(_ context.Context, a *models.Alert) (bool, error) {
	for _, existing := range f.alerts {
		if existing.RuleID == a.RuleID && existing.PeriodStart == a.PeriodStart {
			return false, nil
		}
	}
	a.ID = int64(len(f.alerts) + 1)
	a.Status = models.AlertStatusOpen
	stored := *a
	f.alerts = append(f.alerts, &stored)
	return true, nil
}

func (f *fakeAlertRepo) ListOpenForRule(_ context.Context, ruleID int64) ([]*models.Alert, error) {
	var out []*models.Alert
	for _, a := range f.alerts {
		if a.RuleID == ruleID && a.Status == models.AlertStatusOpen {
			c := *a
			out = append(out, &c)
		}
	}
	return out, nil
}

func (f *fakeAlertRepo) Resolve(_ context.Context, id, customerID int64, reason models.AlertResolvedReason) (*models.Alert, error) {
	for _, a := range f.alerts {
		if a.ID != id || a.CustomerID != customerID {
			continue
		}
		if a.Status != models.AlertStatusOpen {
			return nil, repository.ErrConflict
		}
		a.Status = models.AlertStatusResolved
		a.ResolvedReason = &reason
		c := *a
		return &c, nil
	}
	return nil, repository.ErrNotFound
}

func (f *fakeAlertRepo) ResolveOpenForRule(_ context.Context, ruleID int64, reason models.AlertResolvedReason) (int64, error) {
	f.resolvedForRule = append(f.resolvedForRule, resolveForRuleCall{ruleID, reason})
	var n int64
	for _, a := range f.alerts {
		if a.RuleID == ruleID && a.Status == models.AlertStatusOpen {
			a.Status = models.AlertStatusResolved
			a.ResolvedReason = &reason
			n++
		}
	}
	return n, nil
}

type fakeAlertAggregators struct {
	repository.AggregatorRepository
	names []string
}

func (f *fakeAlertAggregators) GetAll(_ context.Context, _ int64) ([]*models.Aggregator, error) {
	out := make([]*models.Aggregator, len(f.names))
	for i, n := range f.names {
		out[i] = &models.Aggregator{Name: n}
	}
	return out, nil
}

// stubAlertStrategy accepts any settings and returns ev from Evaluate.
type stubAlertStrategy struct {
	typ   models.AlertRuleType
	ev    AlertEvaluation
	calls int
}

func (s *stubAlertStrategy) Type() models.AlertRuleType { return s.typ }
func (s *stubAlertStrategy) Validate(p models.AlertPeriod, st models.AlertRuleSettings) (models.AlertPeriod, models.AlertRuleSettings, []apperr.FieldError) {
	return p, st, nil
}
func (s *stubAlertStrategy) Evaluate(context.Context, *models.AlertRule, time.Time) (AlertEvaluation, error) {
	s.calls++
	return s.ev, nil
}

type alertTestEnv struct {
	svc    *alertService
	rules  *fakeAlertRuleRepo
	alerts *fakeAlertRepo
	stub   *stubAlertStrategy
}

func newAlertTestEnv(strategies ...AlertRuleStrategy) *alertTestEnv {
	stub := &stubAlertStrategy{typ: models.AlertRuleTypeSpendAmount}
	if len(strategies) == 0 {
		strategies = []AlertRuleStrategy{stub}
	}
	alerts := &fakeAlertRepo{}
	rules := &fakeAlertRuleRepo{rules: map[int64]*models.AlertRule{}, alerts: alerts}
	svc := NewAlertService(NewAlertRuleStrategyRegistry(strategies...), rules, alerts,
		&fakeAlertAggregators{names: []string{"provider", "model", "feature"}}).(*alertService)
	return &alertTestEnv{svc: svc, rules: rules, alerts: alerts, stub: stub}
}

func (e *alertTestEnv) addRule(t *testing.T, customerID int64) *models.AlertRule {
	t.Helper()
	r := &models.AlertRule{CustomerID: customerID, Name: "Spend limit", Type: models.AlertRuleTypeSpendAmount,
		Severity: models.AlertSeverityCritical, Period: models.AlertPeriodMonth, Enabled: true,
		Settings: models.AlertRuleSettings{Amount: f64(10)}}
	if err := e.rules.Create(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	return r
}

func validationFields(t *testing.T, err error) []apperr.FieldError {
	t.Helper()
	appErr, ok := apperr.As(err)
	if !ok || appErr.Kind != apperr.KindInvalid {
		t.Fatalf("err = %v, want validation error", err)
	}
	return appErr.Fields
}

func TestEvaluateCustomerFiresOncePerPeriod(t *testing.T) {
	ctx := context.Background()
	env := newAlertTestEnv()
	rule := env.addRule(t, 1)
	env.stub.ev = AlertEvaluation{PeriodStart: "2026-11-01", Triggered: true, Observed: 12, Threshold: 10, Message: "over"}
	now := mustTime(t, "2026-11-22T13:40:00Z")

	for run := 0; run < 2; run++ {
		if err := env.svc.EvaluateCustomer(ctx, 1, now); err != nil {
			t.Fatal(err)
		}
	}
	if len(env.alerts.alerts) != 1 {
		t.Fatalf("alerts = %d, want 1", len(env.alerts.alerts))
	}
	a := env.alerts.alerts[0]
	want := models.Alert{ID: 1, CustomerID: 1, RuleID: rule.ID, Title: "Spend limit", Message: "over",
		Severity: models.AlertSeverityCritical, Status: models.AlertStatusOpen, PeriodStart: "2026-11-01", ObservedValue: 12, ThresholdValue: 10}
	if !reflect.DeepEqual(*a, want) {
		t.Fatalf("alert = %+v, want %+v", *a, want)
	}

	disabled := env.addRule(t, 1)
	disabled.Enabled = false
	_ = env.rules.Update(ctx, disabled)
	env.stub.calls = 0
	if err := env.svc.EvaluateCustomer(ctx, 1, now); err != nil || env.stub.calls != 1 {
		t.Fatalf("evaluations = %d, %v; want only the enabled rule", env.stub.calls, err)
	}
}

func TestEvaluateRuleResolvesEndedPeriod(t *testing.T) {
	ctx := context.Background()
	env := newAlertTestEnv()
	rule := env.addRule(t, 1)
	env.stub.ev = AlertEvaluation{PeriodStart: "2026-10-01", Triggered: true}
	if _, _, err := env.svc.evaluateRule(ctx, rule, time.Now()); err != nil {
		t.Fatal(err)
	}

	env.stub.ev = AlertEvaluation{PeriodStart: "2026-11-01", Triggered: true}
	fired, resolved, err := env.svc.evaluateRule(ctx, rule, time.Now())
	if err != nil || !fired || resolved != 1 {
		t.Fatalf("evaluateRule = %v, %d, %v; want fired and 1 resolved", fired, resolved, err)
	}
	old, current := env.alerts.alerts[0], env.alerts.alerts[1]
	if old.Status != models.AlertStatusResolved || *old.ResolvedReason != models.AlertResolvedPeriodEnded {
		t.Fatalf("October alert = %+v, want resolved period_ended", old)
	}
	if current.Status != models.AlertStatusOpen || current.PeriodStart != "2026-11-01" {
		t.Fatalf("November alert = %+v, want open", current)
	}
}

func TestEvaluateRuleConditionCleared(t *testing.T) {
	ctx := context.Background()
	env := newAlertTestEnv()
	rule := env.addRule(t, 1)
	env.stub.ev = AlertEvaluation{PeriodStart: "2026-11-01", Triggered: true}
	_, _, _ = env.svc.evaluateRule(ctx, rule, time.Now())

	env.stub.ev = AlertEvaluation{PeriodStart: "2026-11-01", Triggered: false}
	fired, resolved, err := env.svc.evaluateRule(ctx, rule, time.Now())
	if err != nil || fired || resolved != 1 {
		t.Fatalf("evaluateRule = %v, %d, %v; want 1 resolved", fired, resolved, err)
	}
	if a := env.alerts.alerts[0]; a.Status != models.AlertStatusResolved || *a.ResolvedReason != models.AlertResolvedConditionCleared {
		t.Fatalf("alert = %+v, want resolved condition_cleared", a)
	}
}

func TestCreateRule(t *testing.T) {
	ctx := context.Background()

	t.Run("evaluates the new rule", func(t *testing.T) {
		env := newAlertTestEnv()
		env.stub.ev = AlertEvaluation{PeriodStart: "2026-11-01", Triggered: true}
		resp, err := env.svc.CreateRule(ctx, 1, &dtos.AlertRuleRequest{
			Name: "  Limit  ", Type: "spend_amount", Severity: "warning", Period: " month ",
			Settings: models.AlertRuleSettings{Amount: f64(10), Dimension: " provider ", Value: " OpenAI "},
		})
		if err != nil {
			t.Fatal(err)
		}
		r := resp.Rule
		if r.Name != "Limit" || r.Period != "month" || !r.Enabled || !r.HasOpenAlert ||
			r.Settings.Dimension != "provider" || r.Settings.Value != "openai" {
			t.Fatalf("rule = %+v", r)
		}
	})

	t.Run("disabled rule is not evaluated", func(t *testing.T) {
		env := newAlertTestEnv()
		disabled := false
		if _, err := env.svc.CreateRule(ctx, 1, &dtos.AlertRuleRequest{Name: "x", Type: "spend_amount", Severity: "warning", Enabled: &disabled}); err != nil {
			t.Fatal(err)
		}
		if env.stub.calls != 0 {
			t.Fatalf("Evaluate calls = %d, want 0", env.stub.calls)
		}
	})

	t.Run("over the limit", func(t *testing.T) {
		env := newAlertTestEnv()
		for i := 0; i < maxAlertRules; i++ {
			env.addRule(t, 1)
		}
		_, err := env.svc.CreateRule(ctx, 1, &dtos.AlertRuleRequest{Name: "x", Type: "spend_amount", Severity: "warning"})
		if !errors.Is(err, errTooManyAlertRules) || err.Error() != "You can have at most 50 alert rules" {
			t.Fatalf("err = %v, want errTooManyAlertRules", err)
		}
	})

	t.Run("validation errors are collected in order", func(t *testing.T) {
		env := newAlertTestEnv(NewSpendAmountAlertStrategy(nil))
		_, err := env.svc.CreateRule(ctx, 1, &dtos.AlertRuleRequest{
			Name: " ", Type: "spend_amount", Severity: "warning", Settings: models.AlertRuleSettings{Percent: f64(5)},
		})
		want := []apperr.FieldError{
			{Field: "Name", Message: "Name is required"},
			{Field: "Period", Message: "Period is required for spend_amount rules"},
			{Field: "settings.amount", Message: "settings.amount is required for spend_amount rules"},
			{Field: "settings.percent", Message: "settings.percent must be empty for spend_amount rules"},
		}
		if got := validationFields(t, err); !reflect.DeepEqual(got, want) {
			t.Fatalf("fields = %v, want %v", got, want)
		}
	})

	t.Run("unknown type and dimension", func(t *testing.T) {
		env := newAlertTestEnv(NewBudgetPercentAlertStrategy(nil), NewSpendAmountAlertStrategy(nil), NewCostSpikeAlertStrategy(nil))
		_, err := env.svc.CreateRule(ctx, 1, &dtos.AlertRuleRequest{
			Name: "x", Type: "forecast", Severity: "warning", Settings: models.AlertRuleSettings{Dimension: "team", Value: "a"},
		})
		want := []apperr.FieldError{
			{Field: "Type", Message: "Type must be one of: budget_percent spend_amount cost_spike"},
			{Field: "settings.dimension", Message: "settings.dimension must be one of: feature model provider"},
		}
		if got := validationFields(t, err); !reflect.DeepEqual(got, want) {
			t.Fatalf("fields = %v, want %v", got, want)
		}
	})

	t.Run("scope needs both parts", func(t *testing.T) {
		env := newAlertTestEnv()
		_, err := env.svc.CreateRule(ctx, 1, &dtos.AlertRuleRequest{Name: "x", Type: "spend_amount", Severity: "warning",
			Settings: models.AlertRuleSettings{Value: strings.Repeat("v", maxScopeValueLen+1)}})
		want := []apperr.FieldError{
			{Field: "settings.dimension", Message: "settings.dimension is required when settings.value is set"},
			{Field: "settings.value", Message: "settings.value must be at most 256 characters"},
		}
		if got := validationFields(t, err); !reflect.DeepEqual(got, want) {
			t.Fatalf("fields = %v, want %v", got, want)
		}

		_, err = env.svc.CreateRule(ctx, 1, &dtos.AlertRuleRequest{Name: "x", Type: "spend_amount", Severity: "warning",
			Settings: models.AlertRuleSettings{Dimension: "feature"}})
		want = []apperr.FieldError{{Field: "settings.value", Message: "settings.value is required when settings.dimension is set"}}
		if got := validationFields(t, err); !reflect.DeepEqual(got, want) {
			t.Fatalf("fields = %v, want %v", got, want)
		}
	})
}

func TestUpdateRule(t *testing.T) {
	ctx := context.Background()

	t.Run("disabling resolves open alerts without evaluating", func(t *testing.T) {
		env := newAlertTestEnv()
		rule := env.addRule(t, 1)
		env.stub.ev = AlertEvaluation{PeriodStart: "2026-11-01", Triggered: true}
		_, _, _ = env.svc.evaluateRule(ctx, rule, time.Now())
		env.stub.calls = 0

		disabled := false
		resp, err := env.svc.UpdateRule(ctx, 1, rule.ID, &dtos.AlertRuleRequest{
			Name: "Renamed", Type: "spend_amount", Severity: "warning", Period: "month", Enabled: &disabled,
			Settings: models.AlertRuleSettings{Amount: f64(10)},
		})
		if err != nil {
			t.Fatal(err)
		}
		if want := []resolveForRuleCall{{rule.ID, models.AlertResolvedRuleDisabled}}; !reflect.DeepEqual(env.alerts.resolvedForRule, want) {
			t.Fatalf("ResolveOpenForRule calls = %+v, want %+v", env.alerts.resolvedForRule, want)
		}
		if env.stub.calls != 0 {
			t.Fatalf("Evaluate calls = %d, want 0", env.stub.calls)
		}
		if r := resp.Rule; r.Enabled || r.HasOpenAlert || r.Name != "Renamed" || r.Severity != models.AlertSeverityWarning {
			t.Fatalf("rule = %+v", r)
		}
	})

	t.Run("enabled update re-evaluates", func(t *testing.T) {
		env := newAlertTestEnv()
		rule := env.addRule(t, 1)
		if _, err := env.svc.UpdateRule(ctx, 1, rule.ID, &dtos.AlertRuleRequest{Name: "x", Type: "spend_amount", Severity: "warning", Period: "day"}); err != nil {
			t.Fatal(err)
		}
		if env.stub.calls != 1 || len(env.alerts.resolvedForRule) != 0 {
			t.Fatalf("Evaluate calls = %d, ResolveOpenForRule = %v", env.stub.calls, env.alerts.resolvedForRule)
		}
	})

	t.Run("type cannot change", func(t *testing.T) {
		env := newAlertTestEnv(&stubAlertStrategy{typ: models.AlertRuleTypeSpendAmount}, &stubAlertStrategy{typ: models.AlertRuleTypeCostSpike})
		rule := env.addRule(t, 1)
		_, err := env.svc.UpdateRule(ctx, 1, rule.ID, &dtos.AlertRuleRequest{Name: "x", Type: "cost_spike", Severity: "warning"})
		want := []apperr.FieldError{{Field: "Type", Message: "Type cannot be changed; create a new rule instead"}}
		if got := validationFields(t, err); !reflect.DeepEqual(got, want) {
			t.Fatalf("fields = %v, want %v", got, want)
		}
	})

	t.Run("another customer's rule", func(t *testing.T) {
		env := newAlertTestEnv()
		rule := env.addRule(t, 1)
		_, err := env.svc.UpdateRule(ctx, 2, rule.ID, &dtos.AlertRuleRequest{Name: "x", Type: "spend_amount", Severity: "warning"})
		if !errors.Is(err, errAlertRuleNotFound) {
			t.Fatalf("err = %v, want errAlertRuleNotFound", err)
		}
		if err := env.svc.DeleteRule(ctx, 2, rule.ID); !errors.Is(err, errAlertRuleNotFound) {
			t.Fatalf("delete err = %v, want errAlertRuleNotFound", err)
		}
	})
}

func TestResolveAlert(t *testing.T) {
	ctx := context.Background()
	env := newAlertTestEnv()
	rule := env.addRule(t, 1)
	env.stub.ev = AlertEvaluation{PeriodStart: "2026-11-01", Triggered: true}
	_, _, _ = env.svc.evaluateRule(ctx, rule, time.Now())

	resp, err := env.svc.ResolveAlert(ctx, 1, 1)
	if err != nil || resp.Alert.Status != models.AlertStatusResolved || *resp.Alert.ResolvedReason != models.AlertResolvedManual {
		t.Fatalf("ResolveAlert = %+v, %v", resp, err)
	}
	if _, err := env.svc.ResolveAlert(ctx, 1, 1); !errors.Is(err, errAlertResolved) {
		t.Fatalf("again: err = %v, want errAlertResolved", err)
	}
	if _, err := env.svc.ResolveAlert(ctx, 2, 1); !errors.Is(err, errAlertNotFound) {
		t.Fatalf("other customer: err = %v, want errAlertNotFound", err)
	}
}

type pagedAlertRepo struct {
	fakeAlertRepo
	page []*models.Alert
}

func (p *pagedAlertRepo) List(context.Context, int64, repository.AlertListFilter) ([]*models.Alert, error) {
	return p.page, nil
}

func TestListAlertsCursor(t *testing.T) {
	ctx := context.Background()
	repo := &pagedAlertRepo{}
	svc := &alertService{alertRepo: repo}

	resp, err := svc.ListAlerts(ctx, 1, repository.AlertListFilter{Limit: 2})
	if err != nil || resp.Alerts == nil || len(resp.Alerts) != 0 || resp.NextCursor != nil {
		t.Fatalf("empty page = %+v, %v; want [] and no cursor", resp, err)
	}

	repo.page = []*models.Alert{{ID: 31}, {ID: 29}}
	resp, _ = svc.ListAlerts(ctx, 1, repository.AlertListFilter{Limit: 2})
	if resp.NextCursor == nil || *resp.NextCursor != 29 {
		t.Fatalf("full page cursor = %v, want 29", resp.NextCursor)
	}
	resp, _ = svc.ListAlerts(ctx, 1, repository.AlertListFilter{Limit: 3})
	if resp.NextCursor != nil {
		t.Fatalf("short page cursor = %v, want nil", *resp.NextCursor)
	}
}
