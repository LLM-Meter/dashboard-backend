package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DashboardWidgetRepository interface {
	// Create stores w at index, or after the last widget of its kind when index is nil.
	Create(ctx context.Context, w *models.DashboardWidget, index *int) error
	// GetAll lists the customer's widgets by kind, then index.
	GetAll(ctx context.Context, customerID int64) ([]*models.DashboardWidget, error)
	Get(ctx context.Context, id int64, customerID int64) (*models.DashboardWidget, error)
	Delete(ctx context.Context, id int64, customerID int64) error
}

type dashboardWidgetRepository struct {
	db *pgxpool.Pool
}

func NewDashboardWidgetRepository(db *pgxpool.Pool) DashboardWidgetRepository {
	return &dashboardWidgetRepository{db: db}
}

const dashboardWidgetColumns = `id, customer_id, kind, type, name, settings, index, created_at, updated_at`

func scanDashboardWidget(row pgx.Row) (*models.DashboardWidget, error) {
	var w models.DashboardWidget
	err := row.Scan(&w.ID, &w.CustomerID, &w.Kind, &w.Type, &w.Name, &w.Settings, &w.Index, &w.CreatedAt, &w.UpdatedAt)
	return &w, err
}

func (r *dashboardWidgetRepository) Create(ctx context.Context, w *models.DashboardWidget, index *int) error {
	query := `
		INSERT INTO llm_meter.dashboard_widgets (customer_id, kind, type, name, settings, index)
		VALUES ($1, $2::varchar, $3, $4, $5,
		        COALESCE($6::int, (SELECT COALESCE(MAX(index) + 1, 0) FROM llm_meter.dashboard_widgets WHERE customer_id = $1 AND kind = $2::varchar)))
		RETURNING id, index, created_at, updated_at
	`
	err := r.db.QueryRow(ctx, query, w.CustomerID, w.Kind, w.Type, w.Name, w.Settings, index).
		Scan(&w.ID, &w.Index, &w.CreatedAt, &w.UpdatedAt)
	if isUniqueViolation(err, "") {
		return ErrConflict
	}
	if err != nil {
		return fmt.Errorf("failed to create dashboard widget: %w", err)
	}
	return nil
}

func (r *dashboardWidgetRepository) GetAll(ctx context.Context, customerID int64) ([]*models.DashboardWidget, error) {
	query := `SELECT ` + dashboardWidgetColumns + ` FROM llm_meter.dashboard_widgets WHERE customer_id = $1 ORDER BY kind, index`
	rows, err := r.db.Query(ctx, query, customerID)
	if err != nil {
		return nil, fmt.Errorf("failed to get dashboard widgets: %w", err)
	}
	defer rows.Close()

	var widgets []*models.DashboardWidget
	for rows.Next() {
		w, err := scanDashboardWidget(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan dashboard widget: %w", err)
		}
		widgets = append(widgets, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate dashboard widgets: %w", err)
	}
	return widgets, nil
}

func (r *dashboardWidgetRepository) Get(ctx context.Context, id int64, customerID int64) (*models.DashboardWidget, error) {
	query := `SELECT ` + dashboardWidgetColumns + ` FROM llm_meter.dashboard_widgets WHERE id = $1 AND customer_id = $2`
	w, err := scanDashboardWidget(r.db.QueryRow(ctx, query, id, customerID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get dashboard widget: %w", err)
	}
	return w, nil
}

func (r *dashboardWidgetRepository) Delete(ctx context.Context, id int64, customerID int64) error {
	query := `DELETE FROM llm_meter.dashboard_widgets WHERE id = $1 AND customer_id = $2`
	result, err := r.db.Exec(ctx, query, id, customerID)
	if err != nil {
		return fmt.Errorf("failed to delete dashboard widget: %w", err)
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
