package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

var (
	errAlertRuleNotFound = apperr.NotFound("Alert rule not found")
	errAlertNotFound     = apperr.NotFound("Alert not found")
	errAlertResolved     = apperr.Conflict("Alert is already resolved")
	errTooManyAlertRules = apperr.Conflict(fmt.Sprintf("You can have at most %d alert rules", maxAlertRules))
)

type AlertService interface {
	ListRules(ctx context.Context, customerID int64) (*dtos.GetAlertRulesResponse, error)
	CreateRule(ctx context.Context, customerID int64, req *dtos.AlertRuleRequest) (*dtos.AlertRuleResponse, error)
	UpdateRule(ctx context.Context, customerID, id int64, req *dtos.AlertRuleRequest) (*dtos.AlertRuleResponse, error)
	DeleteRule(ctx context.Context, customerID, id int64) error
	ListAlerts(ctx context.Context, customerID int64, f repository.AlertListFilter) (*dtos.GetAlertsResponse, error)
	ResolveAlert(ctx context.Context, customerID, id int64) (*dtos.AlertResponse, error)
	Summary(ctx context.Context, customerID int64) (*dtos.AlertSummaryResponse, error)
	// EvaluateCustomer checks every enabled rule of the customer at now, firing and
	// resolving alerts. It keeps going when a rule fails and returns all failures.
	EvaluateCustomer(ctx context.Context, customerID int64, now time.Time) error
	// ResolveEndedPeriods resolves, for every customer, open alerts of periods that ended before now.
	ResolveEndedPeriods(ctx context.Context, now time.Time) error
}

type alertService struct {
	rules          *AlertRuleStrategyRegistry
	ruleRepo       repository.AlertRuleRepository
	alertRepo      repository.AlertRepository
	aggregatorRepo repository.AggregatorRepository
}

func NewAlertService(
	rules *AlertRuleStrategyRegistry,
	ruleRepo repository.AlertRuleRepository,
	alertRepo repository.AlertRepository,
	aggregatorRepo repository.AggregatorRepository,
) AlertService {
	return &alertService{
		rules:          rules,
		ruleRepo:       ruleRepo,
		alertRepo:      alertRepo,
		aggregatorRepo: aggregatorRepo,
	}
}

func (s *alertService) ListRules(ctx context.Context, customerID int64) (*dtos.GetAlertRulesResponse, error) {
	rules, err := s.ruleRepo.List(ctx, customerID)
	if err != nil {
		return nil, err
	}
	return &dtos.GetAlertRulesResponse{Rules: append(make([]*models.AlertRule, 0, len(rules)), rules...)}, nil
}

func (s *alertService) CreateRule(ctx context.Context, customerID int64, req *dtos.AlertRuleRequest) (*dtos.AlertRuleResponse, error) {
	count, err := s.ruleRepo.Count(ctx, customerID)
	if err != nil {
		return nil, err
	}
	if count >= maxAlertRules {
		return nil, errTooManyAlertRules
	}
	rule, err := s.validateRule(ctx, customerID, req, nil)
	if err != nil {
		return nil, err
	}
	if err := s.ruleRepo.Create(ctx, rule); err != nil {
		return nil, err
	}
	if rule.Enabled {
		s.evaluateAndLog(ctx, rule)
	}
	return s.ruleResponse(ctx, rule.ID, customerID)
}

func (s *alertService) UpdateRule(ctx context.Context, customerID, id int64, req *dtos.AlertRuleRequest) (*dtos.AlertRuleResponse, error) {
	existing, err := s.ruleRepo.Get(ctx, id, customerID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, errAlertRuleNotFound
	}
	if err != nil {
		return nil, err
	}
	rule, err := s.validateRule(ctx, customerID, req, existing)
	if err != nil {
		return nil, err
	}
	rule.ID = id
	err = s.ruleRepo.Update(ctx, rule)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, errAlertRuleNotFound
	}
	if err != nil {
		return nil, err
	}
	if rule.Enabled {
		s.evaluateAndLog(ctx, rule)
	} else if _, err := s.alertRepo.ResolveOpenForRule(ctx, id, models.AlertResolvedRuleDisabled); err != nil {
		return nil, err
	}
	return s.ruleResponse(ctx, id, customerID)
}

func (s *alertService) DeleteRule(ctx context.Context, customerID, id int64) error {
	return deleteError(s.ruleRepo.Delete(ctx, id, customerID), errAlertRuleNotFound)
}

// ruleResponse re-reads the rule so has_open_alert and last_triggered_at reflect the evaluation.
func (s *alertService) ruleResponse(ctx context.Context, id, customerID int64) (*dtos.AlertRuleResponse, error) {
	rule, err := s.ruleRepo.Get(ctx, id, customerID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, errAlertRuleNotFound
	}
	if err != nil {
		return nil, err
	}
	return &dtos.AlertRuleResponse{Rule: rule}, nil
}

// evaluateAndLog evaluates a rule the customer just saved. Saving succeeded, so a failed
// evaluation is only logged; the next evaluation after aggregation retries it.
func (s *alertService) evaluateAndLog(ctx context.Context, rule *models.AlertRule) {
	if _, _, err := s.evaluateRule(ctx, rule, time.Now().UTC()); err != nil {
		slog.WarnContext(ctx, "alert rule evaluation failed", "rule_id", rule.ID, "error", err)
	}
}

func (s *alertService) ListAlerts(ctx context.Context, customerID int64, f repository.AlertListFilter) (*dtos.GetAlertsResponse, error) {
	alerts, err := s.alertRepo.List(ctx, customerID, f)
	if err != nil {
		return nil, err
	}
	resp := &dtos.GetAlertsResponse{Alerts: append(make([]*models.Alert, 0, len(alerts)), alerts...)}
	if len(alerts) > 0 && len(alerts) == f.Limit {
		resp.NextCursor = &alerts[len(alerts)-1].ID
	}
	return resp, nil
}

func (s *alertService) ResolveAlert(ctx context.Context, customerID, id int64) (*dtos.AlertResponse, error) {
	alert, err := s.alertRepo.Resolve(ctx, id, customerID, models.AlertResolvedManual)
	switch {
	case errors.Is(err, repository.ErrNotFound):
		return nil, errAlertNotFound
	case errors.Is(err, repository.ErrConflict):
		return nil, errAlertResolved
	case err != nil:
		return nil, err
	}
	return &dtos.AlertResponse{Alert: alert}, nil
}

func (s *alertService) Summary(ctx context.Context, customerID int64) (*dtos.AlertSummaryResponse, error) {
	summary, err := s.alertRepo.Summary(ctx, customerID, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	rules, err := s.ruleRepo.List(ctx, customerID)
	if err != nil {
		return nil, err
	}
	resp := &dtos.AlertSummaryResponse{
		OpenCount:          summary.OpenCount,
		OpenCriticalCount:  summary.OpenCriticalCount,
		RuleCount:          len(rules),
		TriggeredThisMonth: summary.TriggeredThisMonth,
	}
	for _, r := range rules {
		if r.Enabled {
			resp.EnabledRuleCount++
		}
	}
	return resp, nil
}

func (s *alertService) EvaluateCustomer(ctx context.Context, customerID int64, now time.Time) error {
	rules, err := s.ruleRepo.ListEnabled(ctx, customerID)
	if err != nil {
		return err
	}
	var (
		errs     []error
		fired    int
		resolved int
	)
	for _, rule := range rules {
		f, r, err := s.evaluateRule(ctx, rule, now)
		if f {
			fired++
		}
		resolved += r
		if err != nil {
			errs = append(errs, fmt.Errorf("rule %d: %w", rule.ID, err))
		}
	}
	slog.InfoContext(ctx, "alert evaluation", "customer_id", customerID, "rules", len(rules), "fired", fired, "resolved", resolved, "failed", len(errs))
	return errors.Join(errs...)
}

func (s *alertService) ResolveEndedPeriods(ctx context.Context, now time.Time) error {
	n, err := s.alertRepo.ResolveEndedPeriods(ctx, now)
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "alert period rollover", "resolved", n)
	return nil
}

// evaluateRule checks rule at now: open alerts of another period are resolved as
// period_ended, an open alert of this period whose condition no longer holds as
// condition_cleared, and a triggered rule fires once for this period.
func (s *alertService) evaluateRule(ctx context.Context, rule *models.AlertRule, now time.Time) (fired bool, resolved int, err error) {
	strategy, ok := s.rules.Get(rule.Type)
	if !ok {
		return false, 0, fmt.Errorf("unknown alert rule type %q", rule.Type)
	}
	ev, err := strategy.Evaluate(ctx, rule, now)
	if err != nil {
		return false, 0, err
	}

	open, err := s.alertRepo.ListOpenForRule(ctx, rule.ID)
	if err != nil {
		return false, 0, err
	}
	for _, a := range open {
		var reason models.AlertResolvedReason
		switch {
		case a.PeriodStart != ev.PeriodStart:
			reason = models.AlertResolvedPeriodEnded
		case !ev.Triggered:
			reason = models.AlertResolvedConditionCleared
		default:
			continue
		}
		// A concurrent evaluation may have resolved it first.
		if _, err := s.alertRepo.Resolve(ctx, a.ID, rule.CustomerID, reason); err != nil && !errors.Is(err, repository.ErrConflict) {
			return false, resolved, err
		}
		resolved++
	}

	if !ev.Triggered {
		return false, resolved, nil
	}
	fired, err = s.alertRepo.CreateIfAbsent(ctx, &models.Alert{
		CustomerID:     rule.CustomerID,
		RuleID:         rule.ID,
		Title:          rule.Name,
		Message:        ev.Message,
		Severity:       rule.Severity,
		PeriodStart:    ev.PeriodStart,
		ObservedValue:  ev.Observed,
		ThresholdValue: ev.Threshold,
	})
	return fired, resolved, err
}

// validateRule checks a create (existing == nil) or full-replace update request and returns
// the rule to save with normalized fields. All field errors are returned together.
func (s *alertService) validateRule(ctx context.Context, customerID int64, req *dtos.AlertRuleRequest, existing *models.AlertRule) (*models.AlertRule, error) {
	var errs []apperr.FieldError

	name := strings.TrimSpace(req.Name)
	if name == "" {
		errs = append(errs, apperr.Field("Name", "Name is required"))
	}

	typ := models.AlertRuleType(req.Type)
	period := models.AlertPeriod(strings.TrimSpace(req.Period))
	settings := req.Settings
	strategy, ok := s.rules.Get(typ)
	switch {
	case !ok:
		errs = append(errs, apperr.Field("Type", "Type must be one of: "+strings.Join(s.rules.TypeNames(), " ")))
	case existing != nil && typ != existing.Type:
		errs = append(errs, apperr.Field("Type", "Type cannot be changed; create a new rule instead"))
	default:
		var settingErrs []apperr.FieldError
		period, settings, settingErrs = strategy.Validate(period, req.Settings)
		errs = append(errs, settingErrs...)
	}

	dimension, value, scopeErrs, err := s.validateScope(ctx, customerID, req.Settings)
	if err != nil {
		return nil, err
	}
	errs = append(errs, scopeErrs...)
	if len(errs) > 0 {
		return nil, apperr.Validation(errs)
	}

	settings.Dimension, settings.Value = dimension, value
	return &models.AlertRule{
		CustomerID: customerID,
		Name:       name,
		Type:       typ,
		Severity:   models.AlertSeverity(req.Severity),
		Period:     period,
		Settings:   settings,
		Enabled:    req.Enabled == nil || *req.Enabled,
	}, nil
}

// validateScope checks the optional dimension/value filter and returns them trimmed
// (provider values lowercased, as ingestion stores them).
func (s *alertService) validateScope(ctx context.Context, customerID int64, settings models.AlertRuleSettings) (string, string, []apperr.FieldError, error) {
	dimension := strings.TrimSpace(settings.Dimension)
	value := strings.TrimSpace(settings.Value)
	if dimension == "" && value == "" {
		return "", "", nil, nil
	}

	var dimensionErr, valueErr *apperr.FieldError
	switch {
	case dimension == "":
		dimensionErr = &apperr.FieldError{Field: "settings.dimension", Message: "settings.dimension is required when settings.value is set"}
	case utf8.RuneCountInString(dimension) > maxScopeDimensionLen:
		dimensionErr = &apperr.FieldError{Field: "settings.dimension", Message: fmt.Sprintf("settings.dimension must be at most %d characters", maxScopeDimensionLen)}
	default:
		aggregators, err := s.aggregatorRepo.GetAll(ctx, customerID)
		if err != nil {
			return "", "", nil, err
		}
		names := make([]string, len(aggregators))
		for i, a := range aggregators {
			names[i] = a.Name
		}
		if !slices.Contains(names, dimension) {
			slices.Sort(names)
			dimensionErr = &apperr.FieldError{Field: "settings.dimension", Message: "settings.dimension must be one of: " + strings.Join(names, " ")}
		}
	}
	switch {
	case value == "":
		valueErr = &apperr.FieldError{Field: "settings.value", Message: "settings.value is required when settings.dimension is set"}
	case utf8.RuneCountInString(value) > maxScopeValueLen:
		valueErr = &apperr.FieldError{Field: "settings.value", Message: fmt.Sprintf("settings.value must be at most %d characters", maxScopeValueLen)}
	}

	var errs []apperr.FieldError
	for _, e := range []*apperr.FieldError{dimensionErr, valueErr} {
		if e != nil {
			errs = append(errs, *e)
		}
	}
	if dimension == "provider" {
		value = strings.ToLower(value)
	}
	return dimension, value, errs, nil
}
