package repository

import (
	"context"
	"fmt"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/jackc/pgx/v5/pgxpool"
)

type UsageEventRepository interface {
	Create(ctx context.Context, event *models.UsageEvent) error
}

type usageEventRepository struct {
	db *pgxpool.Pool
}

func NewUsageEventRepository(db *pgxpool.Pool) UsageEventRepository {
	return &usageEventRepository{db: db}
}

func (r *usageEventRepository) Create(ctx context.Context, event *models.UsageEvent) error {
	query := `
		INSERT INTO usage_events (
			timestamp, model, provider_id, customer_id, 
			input_tokens, output_tokens, cost, currency, aggregators
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, timestamp
	`
	
	err := r.db.QueryRow(ctx, query,
		event.Timestamp,
		event.Model,
		event.ProviderID,
		event.CustomerID,
		event.InputTokens,
		event.OutputTokens,
		event.Cost,
		event.Currency,
		event.Aggregators,
	).Scan(&event.ID, &event.Timestamp)
	
	if err != nil {
		return fmt.Errorf("failed to create usage event: %w", err)
	}
	
	return nil
}

