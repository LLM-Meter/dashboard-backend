package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// DailyCostAggregationName is the aggregation_watermark.aggregation_name of the daily cost rollup.
const DailyCostAggregationName = "daily_cost_aggregations"

type AggregationWatermarkRepository interface {
	GetCustomerIDs(ctx context.Context, aggregationName string) ([]int64, error)
}

type aggregationWatermarkRepository struct {
	db *pgxpool.Pool
}

func NewAggregationWatermarkRepository(db *pgxpool.Pool) AggregationWatermarkRepository {
	return &aggregationWatermarkRepository{db: db}
}

func (r *aggregationWatermarkRepository) GetCustomerIDs(ctx context.Context, aggregationName string) ([]int64, error) {
	query := `
		SELECT DISTINCT customer_id FROM llm_meter.aggregation_watermark WHERE aggregation_name = $1
	`
	rows, err := r.db.Query(ctx, query, aggregationName)
	if err != nil {
		return nil, fmt.Errorf("failed to get customer IDs: %w", err)
	}
	defer rows.Close()

	var customerIDs []int64
	for rows.Next() {
		var customerID int64
		err := rows.Scan(&customerID)
		if err != nil {
			return nil, fmt.Errorf("failed to scan customer ID: %w", err)
		}
		customerIDs = append(customerIDs, customerID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate customer IDs: %w", err)
	}
	return customerIDs, nil
}
