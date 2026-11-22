package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type AlertRuleRepository interface {
	// Create stores r and fills its ID, CreatedAt and UpdatedAt.
	Create(ctx context.Context, r *models.AlertRule) error
	// List returns the customer's rules ordered by id.
	List(ctx context.Context, customerID int64) ([]*models.AlertRule, error)
	// ListEnabled returns the customer's enabled rules ordered by id.
	ListEnabled(ctx context.Context, customerID int64) ([]*models.AlertRule, error)
	Get(ctx context.Context, id, customerID int64) (*models.AlertRule, error)
	// Update saves name, severity, period, settings and enabled, and fills UpdatedAt.
	// type and customer_id never change.
	Update(ctx context.Context, r *models.AlertRule) error
	Delete(ctx context.Context, id, customerID int64) error
	Count(ctx context.Context, customerID int64) (int, error)
}

type alertRuleRepository struct {
	db *pgxpool.Pool
}

func NewAlertRuleRepository(db *pgxpool.Pool) AlertRuleRepository {
	return &alertRuleRepository{db: db}
}

const alertRuleColumns = `r.id, r.customer_id, r.name, r.type, r.severity, r.period, r.settings, r.enabled, r.created_at, r.updated_at,
	EXISTS (SELECT 1 FROM llm_meter.alerts a WHERE a.rule_id = r.id AND a.status = 'open') AS has_open_alert,
	(SELECT MAX(a.triggered_at) FROM llm_meter.alerts a WHERE a.rule_id = r.id) AS last_triggered_at`

func scanAlertRule(row pgx.Row) (*models.AlertRule, error) {
	var r models.AlertRule
	err := row.Scan(&r.ID, &r.CustomerID, &r.Name, &r.Type, &r.Severity, &r.Period, &r.Settings, &r.Enabled,
		&r.CreatedAt, &r.UpdatedAt, &r.HasOpenAlert, &r.LastTriggeredAt)
	return &r, err
}

func (r *alertRuleRepository) Create(ctx context.Context, rule *models.AlertRule) error {
	query := `
		INSERT INTO llm_meter.alert_rules (customer_id, name, type, severity, period, settings, enabled)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, created_at, updated_at
	`
	err := r.db.QueryRow(ctx, query, rule.CustomerID, rule.Name, rule.Type, rule.Severity, rule.Period, rule.Settings, rule.Enabled).
		Scan(&rule.ID, &rule.CreatedAt, &rule.UpdatedAt)
	if err != nil {
		return fmt.Errorf("failed to create alert rule: %w", err)
	}
	return nil
}

func (r *alertRuleRepository) List(ctx context.Context, customerID int64) ([]*models.AlertRule, error) {
	return r.list(ctx, `SELECT `+alertRuleColumns+` FROM llm_meter.alert_rules r WHERE r.customer_id = $1 ORDER BY r.id`, customerID)
}

func (r *alertRuleRepository) ListEnabled(ctx context.Context, customerID int64) ([]*models.AlertRule, error) {
	return r.list(ctx, `SELECT `+alertRuleColumns+` FROM llm_meter.alert_rules r WHERE r.customer_id = $1 AND r.enabled ORDER BY r.id`, customerID)
}

func (r *alertRuleRepository) list(ctx context.Context, query string, customerID int64) ([]*models.AlertRule, error) {
	rows, err := r.db.Query(ctx, query, customerID)
	if err != nil {
		return nil, fmt.Errorf("failed to list alert rules: %w", err)
	}
	defer rows.Close()

	var rules []*models.AlertRule
	for rows.Next() {
		rule, err := scanAlertRule(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan alert rule: %w", err)
		}
		rules = append(rules, rule)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate alert rules: %w", err)
	}
	return rules, nil
}

func (r *alertRuleRepository) Get(ctx context.Context, id, customerID int64) (*models.AlertRule, error) {
	query := `SELECT ` + alertRuleColumns + ` FROM llm_meter.alert_rules r WHERE r.id = $1 AND r.customer_id = $2`
	rule, err := scanAlertRule(r.db.QueryRow(ctx, query, id, customerID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get alert rule: %w", err)
	}
	return rule, nil
}

func (r *alertRuleRepository) Update(ctx context.Context, rule *models.AlertRule) error {
	query := `
		UPDATE llm_meter.alert_rules
		SET name = $3, severity = $4, period = $5, settings = $6, enabled = $7
		WHERE id = $1 AND customer_id = $2
		RETURNING updated_at
	`
	err := r.db.QueryRow(ctx, query, rule.ID, rule.CustomerID, rule.Name, rule.Severity, rule.Period, rule.Settings, rule.Enabled).
		Scan(&rule.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("failed to update alert rule: %w", err)
	}
	return nil
}

func (r *alertRuleRepository) Delete(ctx context.Context, id, customerID int64) error {
	query := `DELETE FROM llm_meter.alert_rules WHERE id = $1 AND customer_id = $2`
	result, err := r.db.Exec(ctx, query, id, customerID)
	if err != nil {
		return fmt.Errorf("failed to delete alert rule: %w", err)
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *alertRuleRepository) Count(ctx context.Context, customerID int64) (int, error) {
	var n int
	if err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM llm_meter.alert_rules WHERE customer_id = $1`, customerID).Scan(&n); err != nil {
		return 0, fmt.Errorf("failed to count alert rules: %w", err)
	}
	return n, nil
}
