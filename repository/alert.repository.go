package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type AlertListFilter struct {
	Status   *models.AlertStatus // nil = all
	Limit    int
	BeforeID *int64 // keyset cursor: only ids < BeforeID
}

type AlertSummary struct {
	OpenCount          int
	OpenCriticalCount  int
	TriggeredThisMonth int
}

type AlertRepository interface {
	// CreateIfAbsent inserts a, unless the rule already has an alert for a.PeriodStart.
	CreateIfAbsent(ctx context.Context, a *models.Alert) (bool, error)
	ListOpenForRule(ctx context.Context, ruleID int64) ([]*models.Alert, error)
	// List returns the customer's alerts newest first (ORDER BY id DESC LIMIT f.Limit).
	List(ctx context.Context, customerID int64, f AlertListFilter) ([]*models.Alert, error)
	// Resolve resolves the customer's open alert. ErrNotFound if absent, ErrConflict if already resolved.
	Resolve(ctx context.Context, id, customerID int64, reason models.AlertResolvedReason) (*models.Alert, error)
	// ResolveOpenForRule resolves every open alert of the rule; returns how many.
	ResolveOpenForRule(ctx context.Context, ruleID int64, reason models.AlertResolvedReason) (int64, error)
	// ResolveEndedPeriods resolves open alerts whose period_start is before their rule's current period at now.
	ResolveEndedPeriods(ctx context.Context, now time.Time) (int64, error)
	Summary(ctx context.Context, customerID int64, now time.Time) (AlertSummary, error)
}

type alertRepository struct {
	db *pgxpool.Pool
}

func NewAlertRepository(db *pgxpool.Pool) AlertRepository {
	return &alertRepository{db: db}
}

const alertColumns = `id, customer_id, rule_id, title, message, severity, status, period_start::text,
	observed_value, threshold_value, triggered_at, resolved_at, resolved_reason`

func scanAlert(row pgx.Row) (*models.Alert, error) {
	var a models.Alert
	err := row.Scan(&a.ID, &a.CustomerID, &a.RuleID, &a.Title, &a.Message, &a.Severity, &a.Status, &a.PeriodStart,
		&a.ObservedValue, &a.ThresholdValue, &a.TriggeredAt, &a.ResolvedAt, &a.ResolvedReason)
	return &a, err
}

func (r *alertRepository) CreateIfAbsent(ctx context.Context, a *models.Alert) (bool, error) {
	query := `
		INSERT INTO llm_meter.alerts (customer_id, rule_id, title, message, severity, period_start, observed_value, threshold_value)
		VALUES ($1, $2, $3, $4, $5, $6::date, $7, $8)
		ON CONFLICT (rule_id, period_start) DO NOTHING
		RETURNING id, status, triggered_at
	`
	err := r.db.QueryRow(ctx, query, a.CustomerID, a.RuleID, a.Title, a.Message, a.Severity, a.PeriodStart, a.ObservedValue, a.ThresholdValue).
		Scan(&a.ID, &a.Status, &a.TriggeredAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to create alert: %w", err)
	}
	return true, nil
}

func (r *alertRepository) ListOpenForRule(ctx context.Context, ruleID int64) ([]*models.Alert, error) {
	query := `SELECT ` + alertColumns + ` FROM llm_meter.alerts WHERE rule_id = $1 AND status = 'open' ORDER BY id`
	return r.list(ctx, query, ruleID)
}

func (r *alertRepository) List(ctx context.Context, customerID int64, f AlertListFilter) ([]*models.Alert, error) {
	query := `
		SELECT ` + alertColumns + `
		FROM llm_meter.alerts
		WHERE customer_id = $1
		  AND ($2::text IS NULL OR status = $2::text)
		  AND ($3::bigint IS NULL OR id < $3::bigint)
		ORDER BY id DESC
		LIMIT $4
	`
	return r.list(ctx, query, customerID, f.Status, f.BeforeID, f.Limit)
}

func (r *alertRepository) list(ctx context.Context, query string, args ...any) ([]*models.Alert, error) {
	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list alerts: %w", err)
	}
	defer rows.Close()

	var alerts []*models.Alert
	for rows.Next() {
		a, err := scanAlert(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan alert: %w", err)
		}
		alerts = append(alerts, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate alerts: %w", err)
	}
	return alerts, nil
}

func (r *alertRepository) Resolve(ctx context.Context, id, customerID int64, reason models.AlertResolvedReason) (*models.Alert, error) {
	query := `
		UPDATE llm_meter.alerts
		SET status = 'resolved', resolved_at = NOW(), resolved_reason = $3
		WHERE id = $1 AND customer_id = $2 AND status = 'open'
		RETURNING ` + alertColumns
	a, err := scanAlert(r.db.QueryRow(ctx, query, id, customerID, reason))
	if err == nil {
		return a, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("failed to resolve alert: %w", err)
	}

	var exists int
	err = r.db.QueryRow(ctx, `SELECT 1 FROM llm_meter.alerts WHERE id = $1 AND customer_id = $2`, id, customerID).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get alert: %w", err)
	}
	return nil, ErrConflict
}

func (r *alertRepository) ResolveOpenForRule(ctx context.Context, ruleID int64, reason models.AlertResolvedReason) (int64, error) {
	query := `
		UPDATE llm_meter.alerts
		SET status = 'resolved', resolved_at = NOW(), resolved_reason = $2
		WHERE rule_id = $1 AND status = 'open'
	`
	result, err := r.db.Exec(ctx, query, ruleID, reason)
	if err != nil {
		return 0, fmt.Errorf("failed to resolve alerts of rule %d: %w", ruleID, err)
	}
	return result.RowsAffected(), nil
}

func (r *alertRepository) ResolveEndedPeriods(ctx context.Context, now time.Time) (int64, error) {
	query := `
		UPDATE llm_meter.alerts a
		SET status = 'resolved', resolved_at = NOW(), resolved_reason = 'period_ended'
		FROM llm_meter.alert_rules r
		WHERE a.rule_id = r.id AND a.status = 'open'
		  AND a.period_start < CASE r.period
		        WHEN 'day'   THEN ($1::timestamptz AT TIME ZONE 'UTC')::date
		        WHEN 'week'  THEN date_trunc('week',  $1::timestamptz AT TIME ZONE 'UTC')::date
		        WHEN 'month' THEN date_trunc('month', $1::timestamptz AT TIME ZONE 'UTC')::date
		      END
	`
	result, err := r.db.Exec(ctx, query, now)
	if err != nil {
		return 0, fmt.Errorf("failed to resolve alerts of ended periods: %w", err)
	}
	return result.RowsAffected(), nil
}

func (r *alertRepository) Summary(ctx context.Context, customerID int64, now time.Time) (AlertSummary, error) {
	query := `
		SELECT COUNT(*) FILTER (WHERE status = 'open'),
		       COUNT(*) FILTER (WHERE status = 'open' AND severity = 'critical'),
		       COUNT(*) FILTER (WHERE triggered_at >= date_trunc('month', $2::timestamptz AT TIME ZONE 'UTC') AT TIME ZONE 'UTC')
		FROM llm_meter.alerts WHERE customer_id = $1
	`
	var s AlertSummary
	if err := r.db.QueryRow(ctx, query, customerID, now).Scan(&s.OpenCount, &s.OpenCriticalCount, &s.TriggeredThisMonth); err != nil {
		return AlertSummary{}, fmt.Errorf("failed to summarize alerts: %w", err)
	}
	return s, nil
}
