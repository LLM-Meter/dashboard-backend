package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type InsertResult struct {
	Inserted    bool    // false → duplicate
	Cost        float64 // stored row's cost (for duplicates: the existing row's)
	CostSource  string
	PricedModel *string
}

type UsageEventRepository interface {
	// InsertMany inserts events in one transaction; results are in input order.
	// Events must be unique by (event_id, timestamp) within the call.
	InsertMany(ctx context.Context, events []*models.UsageEvent) ([]InsertResult, error)
	ListUnpricedModels(ctx context.Context, customerID int64, start, end string) ([]dtos.UnpricedModel, error)
}

type usageEventRepository struct {
	db *pgxpool.Pool
}

func NewUsageEventRepository(db *pgxpool.Pool) UsageEventRepository {
	return &usageEventRepository{db: db}
}

const insertUsageEventQuery = `
	INSERT INTO llm_meter.usage_events
	  (event_id, timestamp, model, priced_model, provider_id, customer_id,
	   input_tokens, cached_input_tokens, cache_write_tokens, cache_write_1h_tokens,
	   output_tokens, reasoning_tokens, service_tier, cost, cost_source, currency, aggregators)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, 'USD', $16)
	ON CONFLICT (customer_id, event_id, timestamp) DO NOTHING
	RETURNING cost::float8, cost_source, priced_model
`

const selectExistingUsageEventQuery = `
	SELECT cost::float8, cost_source, priced_model
	FROM llm_meter.usage_events
	WHERE customer_id = $1 AND event_id = $2 AND timestamp = $3
`

func (r *usageEventRepository) InsertMany(ctx context.Context, events []*models.UsageEvent) ([]InsertResult, error) {
	if len(events) == 0 {
		return nil, nil
	}

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	batch := &pgx.Batch{}
	for _, e := range events {
		batch.Queue(insertUsageEventQuery,
			e.EventID, e.Timestamp, e.Model, e.PricedModel, e.ProviderID, e.CustomerID,
			e.InputTokens, e.CachedInputTokens, e.CacheWriteTokens, e.CacheWrite1hTokens,
			e.OutputTokens, e.ReasoningTokens, e.ServiceTier, e.Cost, e.CostSource, e.Aggregators,
		)
	}

	results := make([]InsertResult, len(events))
	var duplicates []int
	br := tx.SendBatch(ctx, batch)
	for i := range events {
		res := &results[i]
		err := br.QueryRow().Scan(&res.Cost, &res.CostSource, &res.PricedModel)
		switch {
		case err == nil:
			res.Inserted = true
		case errors.Is(err, pgx.ErrNoRows):
			duplicates = append(duplicates, i)
		default:
			_ = br.Close()
			return nil, fmt.Errorf("failed to insert usage event %d: %w", i, err)
		}
	}
	if err := br.Close(); err != nil {
		return nil, fmt.Errorf("failed to insert usage events: %w", err)
	}

	if len(duplicates) > 0 {
		lookup := &pgx.Batch{}
		for _, i := range duplicates {
			e := events[i]
			lookup.Queue(selectExistingUsageEventQuery, e.CustomerID, e.EventID, e.Timestamp)
		}
		lr := tx.SendBatch(ctx, lookup)
		for _, i := range duplicates {
			res := &results[i]
			if err := lr.QueryRow().Scan(&res.Cost, &res.CostSource, &res.PricedModel); err != nil {
				_ = lr.Close()
				return nil, fmt.Errorf("failed to load duplicate usage event %d: %w", i, err)
			}
		}
		if err := lr.Close(); err != nil {
			return nil, fmt.Errorf("failed to load duplicate usage events: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit usage events: %w", err)
	}
	return results, nil
}

// ListUnpricedModels returns up to 100 unpriced (provider, model) pairs for the UTC date range [start, end].
func (r *usageEventRepository) ListUnpricedModels(ctx context.Context, customerID int64, start, end string) ([]dtos.UnpricedModel, error) {
	query := `
		SELECT COALESCE(provider_id, ''), model, COUNT(*), MIN(timestamp), MAX(timestamp)
		FROM llm_meter.usage_events
		WHERE customer_id = $1
		  AND cost_source = 'unpriced'
		  AND timestamp >= ($2::date)::timestamp AT TIME ZONE 'UTC'
		  AND timestamp <  ($3::date + 1)::timestamp AT TIME ZONE 'UTC'
		GROUP BY provider_id, model
		ORDER BY COUNT(*) DESC
		LIMIT 100
	`
	rows, err := r.db.Query(ctx, query, customerID, start, end)
	if err != nil {
		return nil, fmt.Errorf("failed to list unpriced models: %w", err)
	}
	defer rows.Close()

	unpriced := []dtos.UnpricedModel{}
	for rows.Next() {
		var m dtos.UnpricedModel
		if err := rows.Scan(&m.Provider, &m.Model, &m.EventCount, &m.FirstSeen, &m.LastSeen); err != nil {
			return nil, fmt.Errorf("failed to scan unpriced model: %w", err)
		}
		m.FirstSeen = m.FirstSeen.UTC()
		m.LastSeen = m.LastSeen.UTC()
		unpriced = append(unpriced, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to list unpriced models: %w", err)
	}
	return unpriced, nil
}
