package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// AggregationRepository rolls raw usage events up into daily_cost_aggregations.
type AggregationRepository interface {
	// AggregateCustomer folds the customer's events ingested since its watermark into the
	// daily totals and advances the watermark, atomically. When at least one event was
	// aggregated, onAggregated runs inside the same transaction before commit; its error
	// rolls everything back.
	AggregateCustomer(ctx context.Context, customerID int64, onAggregated func(tx pgx.Tx) error) error
}

type aggregationRepository struct {
	db *pgxpool.Pool
}

func NewAggregationRepository(db *pgxpool.Pool) AggregationRepository {
	return &aggregationRepository{db: db}
}

// aggregationQuery rolls up events ingested after the customer's watermark into
// daily_cost_aggregations. Events are selected by ingested_at (not timestamp) so late
// events are never skipped; the 30-second lag leaves room for ingestion transactions
// that started earlier (and so got an older ingested_at) to commit before the watermark
// moves past them.
const aggregationQuery = `
WITH watermark AS (
    SELECT last_processed_ingested_at
    FROM llm_meter.aggregation_watermark
    WHERE customer_id = $1 AND aggregation_name = 'daily_cost_aggregations'
    FOR UPDATE
),
selected_events AS (
    SELECT *
    FROM llm_meter.usage_events
    WHERE customer_id = $1
      AND ingested_at >  COALESCE((SELECT last_processed_ingested_at FROM watermark), TIMESTAMPTZ '1970-01-01 00:00:00+00')
      AND ingested_at <= NOW() - INTERVAL '30 seconds'
),
expanded AS (
    SELECT
        e.customer_id,
        (e.timestamp AT TIME ZONE 'UTC')::date AS date,
        d.key   AS aggregator_name,
        d.value AS aggregator_value,
        a.type  AS aggregator_type,
        a.id    AS aggregator_id,
        e.cost,
        e.input_tokens,
        e.cached_input_tokens,
        e.cache_write_tokens + e.cache_write_1h_tokens AS cache_write_tokens,
        e.output_tokens,
        e.reasoning_tokens
    FROM selected_events e
    CROSS JOIN LATERAL jsonb_each_text(e.aggregators) d
    JOIN llm_meter.aggregators a ON d.key = a.name AND e.customer_id = a.customer_id
),
inserted AS (
    INSERT INTO llm_meter.daily_cost_aggregations (
        customer_id, date, aggregator_name, aggregator_value, aggregator_id, aggregator_type,
        cost, input_tokens, cached_input_tokens, cache_write_tokens, output_tokens, reasoning_tokens,
        event_count, currency, created_at, updated_at
    )
    SELECT customer_id, date, aggregator_name, aggregator_value, aggregator_id, aggregator_type,
           SUM(cost), SUM(input_tokens), SUM(cached_input_tokens), SUM(cache_write_tokens),
           SUM(output_tokens), SUM(reasoning_tokens), COUNT(*), 'USD', NOW(), NOW()
    FROM expanded
    GROUP BY customer_id, date, aggregator_name, aggregator_value, aggregator_id, aggregator_type
    ON CONFLICT (customer_id, date, aggregator_name, aggregator_value) DO UPDATE SET
        cost                = daily_cost_aggregations.cost                + EXCLUDED.cost,
        input_tokens        = daily_cost_aggregations.input_tokens        + EXCLUDED.input_tokens,
        cached_input_tokens = daily_cost_aggregations.cached_input_tokens + EXCLUDED.cached_input_tokens,
        cache_write_tokens  = daily_cost_aggregations.cache_write_tokens  + EXCLUDED.cache_write_tokens,
        output_tokens       = daily_cost_aggregations.output_tokens       + EXCLUDED.output_tokens,
        reasoning_tokens    = daily_cost_aggregations.reasoning_tokens    + EXCLUDED.reasoning_tokens,
        event_count         = daily_cost_aggregations.event_count         + EXCLUDED.event_count,
        updated_at          = NOW()
    RETURNING 1
)
UPDATE llm_meter.aggregation_watermark
SET last_processed_ingested_at = COALESCE(
        (SELECT MAX(ingested_at) FROM selected_events),
        last_processed_ingested_at)
WHERE customer_id = $1 AND aggregation_name = 'daily_cost_aggregations'
RETURNING (SELECT COUNT(*) FROM selected_events);
`

func (r *aggregationRepository) AggregateCustomer(ctx context.Context, customerID int64, onAggregated func(tx pgx.Tx) error) error {
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	// No row means the customer has no watermark, so nothing was aggregated.
	var aggregated int64
	err = tx.QueryRow(ctx, aggregationQuery, customerID).Scan(&aggregated)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("failed to aggregate customer %d: %w", customerID, err)
	}
	if aggregated > 0 && onAggregated != nil {
		if err := onAggregated(tx); err != nil {
			return fmt.Errorf("after aggregating customer %d: %w", customerID, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}
