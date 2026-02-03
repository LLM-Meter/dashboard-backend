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
		WITH pricing AS (
			SELECT 
				input_cost_per_1m,
				output_cost_per_1m
			FROM llm_meter.llm_model
			WHERE provider = $3::text
			  AND model = $2::text
			  AND $1::timestamptz >= effective_from
			  AND (effective_to IS NULL OR $1::timestamptz < effective_to)
			LIMIT 1
		)
		INSERT INTO llm_meter.usage_events (timestamp, model, provider_id, customer_id, input_tokens, output_tokens, cost, currency, aggregators)
		SELECT 
			$1::timestamptz,
			$2::text,
			$3::text,
			$4::bigint,
			$5::bigint,
			$6::bigint,
			COALESCE(
				($5::bigint::decimal / 1000000.0) * p.input_cost_per_1m + 
				($6::bigint::decimal / 1000000.0) * p.output_cost_per_1m,
				0
			),
			$7::text,
			$8::jsonb
		FROM pricing p
		RETURNING id, timestamp, cost
	`

	err := r.db.QueryRow(ctx, query,
		event.Timestamp,
		event.Model,
		event.ProviderID,
		event.CustomerID,
		event.InputTokens,
		event.OutputTokens,
		event.Currency,
		event.Aggregators,
	).Scan(&event.ID, &event.Timestamp, &event.Cost)

	if err != nil {
		return fmt.Errorf("failed to create usage event: %w", err)
	}

	return nil
}
