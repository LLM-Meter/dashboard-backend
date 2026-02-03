package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DashboardRepository interface {
	GetTopCostsByAggregator(ctx context.Context, customerID int64, aggregatorName string, startDate, endDate time.Time, limit int) ([]models.DailyCostAggregation, error)
}

type dashboardRepository struct {
	db *pgxpool.Pool
}

func NewDashboardRepository(db *pgxpool.Pool) DashboardRepository {
	return &dashboardRepository{db: db}
}

func (r *dashboardRepository) GetTopCostsByAggregator(ctx context.Context, customerID int64, aggregatorName string, startDate, endDate time.Time, limit int) ([]models.DailyCostAggregation, error) {
	query := `
		SELECT 
			customer_id,
			date,
			aggregator_name,
			aggregator_value,
			cost,
			input_tokens,
			output_tokens,
			currency,
			aggregator_id,
			aggregator_type,
			created_at,
			updated_at
		FROM llm_meter.daily_cost_aggregations
		WHERE customer_id = $1
		  AND aggregator_name = $2
		  AND date BETWEEN $3 AND $4
		ORDER BY cost DESC
		LIMIT $5
	`

	rows, err := r.db.Query(ctx, query, customerID, aggregatorName, startDate, endDate, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to query top costs: %w", err)
	}
	defer rows.Close()

	var results []models.DailyCostAggregation
	for rows.Next() {
		var agg models.DailyCostAggregation
		err := rows.Scan(
			&agg.CustomerID,
			&agg.Date,
			&agg.AggregatorName,
			&agg.AggregatorValue,
			&agg.Cost,
			&agg.InputTokens,
			&agg.OutputTokens,
			&agg.Currency,
			&agg.AggregatorID,
			&agg.AggregatorType,
			&agg.CreatedAt,
			&agg.UpdatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan aggregation: %w", err)
		}
		results = append(results, agg)
	}

	return results, rows.Err()
}
