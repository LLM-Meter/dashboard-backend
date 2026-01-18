package repository

import (
	"context"
	"fmt"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/jackc/pgx/v5/pgxpool"
)

type AggregationWatermarkRepository interface {
	Create(ctx context.Context, watermark *models.AggregationWatermark) error
}

type aggregationWatermarkRepository struct {
	db *pgxpool.Pool
}

func NewAggregationWatermarkRepository(db *pgxpool.Pool) AggregationWatermarkRepository {
	return &aggregationWatermarkRepository{db: db}
}

func (r *aggregationWatermarkRepository) Create(ctx context.Context, watermark *models.AggregationWatermark) error {
	query := `
		INSERT INTO aggregation_watermark (aggregation_name, customer_id, last_event_timestamp)
		VALUES ($1, $2, $3)
		RETURNING id 
	`
	err := r.db.QueryRow(ctx, query, watermark.AggregationName, watermark.CustomerID, watermark.LastEventTimestamp).Scan(&watermark.ID)
	if err != nil {
		return fmt.Errorf("failed to create aggregation watermark: %w", err)
	}
	return nil
}
