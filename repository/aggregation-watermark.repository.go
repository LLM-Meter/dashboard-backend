package repository

import (
	"context"
	"fmt"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/jackc/pgx/v5/pgxpool"
)

type AggregationWatermarkRepository interface {
	Create(ctx context.Context, watermark *models.AggregationWatermark) error
	GetCustomerIDs(ctx context.Context, aggregationName string) ([]int64, error)
}

type aggregationWatermarkRepository struct {
	db *pgxpool.Pool
}

func NewAggregationWatermarkRepository(db *pgxpool.Pool) AggregationWatermarkRepository {
	return &aggregationWatermarkRepository{db: db}
}

func (r *aggregationWatermarkRepository) Create(ctx context.Context, watermark *models.AggregationWatermark) error {
	query := `
		INSERT INTO llm_meter.aggregation_watermark (aggregation_name, customer_id, last_processed_event_timestamp)
		VALUES ($1, $2, $3)
		RETURNING id 
	`
	err := r.db.QueryRow(ctx, query, watermark.AggregationName, watermark.CustomerID, watermark.LastProcessedEventTimestamp).Scan(&watermark.ID)
	if err != nil {
		return fmt.Errorf("failed to create aggregation watermark: %w", err)
	}
	return nil
}

func (r *aggregationWatermarkRepository) GetCustomerIDs(ctx context.Context, aggregationName string) ([]int64, error) {
	query := `
		SELECT DISTINCT customer_id FROM llm_meter.aggregation_watermark WHERE aggregation_name = $1
	`
	rows, err := r.db.Query(ctx, query, aggregationName)
	if err != nil {
		return nil, fmt.Errorf("failed to get customer IDs: %w", err)
	}
	if err := rows.Err(); err != nil {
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
	return customerIDs, nil
}
