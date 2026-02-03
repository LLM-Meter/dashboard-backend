package service

import (
	"context"
	"fmt"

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
	// take the custoemr id from the job and take all the events that
	// come after the last watermark for that customer

	tx, err := w.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return err
	}

	// Always ensure rollback unless committed
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	query := `
	WITH watermark AS (
	    SELECT last_processed_event_timestamp
	    FROM llm_meter.aggregation_watermark
	    WHERE customer_id = $1
	      AND aggregation_name = 'daily_cost_aggregations'
	    FOR UPDATE
	),
		
	selected_events AS (
	    SELECT *
	    FROM llm_meter.usage_events
	    WHERE customer_id = $1
	      AND timestamp >
	          COALESCE(
	            (SELECT last_processed_event_timestamp FROM watermark),
	            TIMESTAMP '1970-01-01'
	          )
	),
		
	expanded AS (
	    SELECT
	        e.customer_id,
	        DATE(e.timestamp) AS date,
	        d.key   AS aggregator_name,
	        d.value AS aggregator_value,
			a.type AS aggregator_type,
			a.id AS aggregator_id,
	        e.cost,
	        e.input_tokens,
	        e.output_tokens,
	        e.timestamp
	    FROM selected_events e
	    CROSS JOIN LATERAL jsonb_each_text(e.aggregators) d
		JOIN llm_meter.aggregators a ON d.key = a.name AND e.customer_id = a.customer_id
	),
		
	inserted AS (
	    INSERT INTO llm_meter.daily_cost_aggregations (
	        customer_id,
	        date,
	        aggregator_name,
	        aggregator_value,
			aggregator_id,
			aggregator_type,
	        cost,
	        input_tokens,
	        output_tokens,
	        currency,
	        created_at,
	        updated_at
	    )
	    SELECT
	        customer_id,
	        date,
	        aggregator_name,
	        aggregator_value,
	        aggregator_id,
	        aggregator_type,
	        SUM(cost),
	        SUM(input_tokens),
	        SUM(output_tokens),
	        'USD',
	        NOW(),
	        NOW()
	    FROM expanded
	    GROUP BY
	        customer_id,
	        date,
	        aggregator_name,
	        aggregator_value,
			aggregator_id,
        	aggregator_type
	    ON CONFLICT (customer_id, date, aggregator_name, aggregator_value)
	    DO UPDATE SET
	        cost = daily_cost_aggregations.cost + EXCLUDED.cost,
	        input_tokens = daily_cost_aggregations.input_tokens + EXCLUDED.input_tokens,
	        output_tokens = daily_cost_aggregations.output_tokens + EXCLUDED.output_tokens,
	        updated_at = NOW()
	    RETURNING 1
	)
		
	UPDATE llm_meter.aggregation_watermark
	SET last_processed_event_timestamp =
	    COALESCE(
	        (SELECT MAX(timestamp) FROM selected_events),
	        last_processed_event_timestamp,
	        TIMESTAMP '1970-01-01'
	    )
	WHERE customer_id = $1
	  AND aggregation_name = 'daily_cost_aggregations';
	`
	_, err = tx.Exec(ctx, query, job.Args.CustomerID)
	if err != nil {
		return fmt.Errorf("failed to execute query: %w", err)
	}

	err = tx.Commit(ctx)
	if err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	fmt.Println("aggregation worker completed for customer", job.Args.CustomerID)

	return nil
}
