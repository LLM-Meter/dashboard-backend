package service

import (
	"context"
	"fmt"
	"log"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
)

type AggregationWorker struct {
	river.WorkerDefaults[AggregationJobArgs]
	db *pgxpool.Pool
}

func NewAggregationWorker(db *pgxpool.Pool) *AggregationWorker {
	return &AggregationWorker{db: db}
}

func (w *AggregationWorker) Work(ctx context.Context, job *river.Job[AggregationJobArgs]) error {
	eventIDs := job.Args.EventIDs
	aggregationType := job.Args.AggregationType
	customerID := job.Args.CustomerID
	aggregatorName := job.Args.AggregatorName
	batchNumber := job.Args.BatchNumber

	log.Printf("Processing batch %d: %d events for customer %d, aggregator %s",
		batchNumber, len(eventIDs), customerID, aggregatorName)

	tx, err := w.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	aggregationsUpserted, err := w.aggregateEvents(ctx, tx, eventIDs, aggregatorName)
	if err != nil {
		return fmt.Errorf("failed to aggregate events: %w", err)
	}

	if err := w.updateWatermark(ctx, tx, eventIDs, aggregationType, customerID, aggregatorName); err != nil {
		return fmt.Errorf("failed to update watermark: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	log.Printf("Batch %d completed: %d events -> %d aggregations (customer %d, aggregator %s)",
		batchNumber, len(eventIDs), aggregationsUpserted, customerID, aggregatorName)
	return nil
}

func (w *AggregationWorker) updateWatermark(ctx context.Context, tx pgx.Tx, eventIDs []int64, aggregationType string, customerID int64, aggregatorName string) error {
	query := `
		INSERT INTO aggregation_watermark (
			aggregation_name,
			customer_id,
			aggregator_name,
			last_processed_at,
			events_processed,
			last_run_at
		)
		SELECT
			$1,
			$2,
			$3,
			MAX(e.timestamp),
			COUNT(*),
			NOW()
		FROM usage_events e
		WHERE e.id = ANY($4)
		ON CONFLICT (aggregation_name, customer_id, aggregator_name) DO UPDATE
		SET last_processed_at = GREATEST(
				aggregation_watermark.last_processed_at,
				EXCLUDED.last_processed_at
			),
			events_processed = aggregation_watermark.events_processed + EXCLUDED.events_processed,
			last_run_at = NOW(),
			updated_at = NOW()
	`
	_, err := tx.Exec(ctx, query, aggregationType, customerID, aggregatorName, eventIDs)
	return err
}

func (w *AggregationWorker) aggregateEvents(ctx context.Context, tx pgx.Tx, eventIDs []int64, aggregatorName string) (int64, error) {
	var count int64
	err := tx.QueryRow(ctx, "SELECT aggregate_daily_costs_batch($1, $2)", eventIDs, aggregatorName).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to call aggregate_daily_costs_batch: %w", err)
	}
	return count, nil
}
