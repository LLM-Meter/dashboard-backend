package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type AggregatorRepository interface {
	Create(ctx context.Context, aggregator *models.Aggregator) error
	CreateBulk(ctx context.Context, aggregators []*models.Aggregator) error
	GetPossibleValues(ctx context.Context, customerID int64, dimension string) ([]string, error)
	GetAll(ctx context.Context, customerID int64) ([]*models.Aggregator, error)
	// DimensionValues returns, sorted and de-duplicated, up to limit values of the customer's
	// aggregator name: those seen in daily_cost_aggregations over the last 90 UTC days plus
	// the aggregator's possible_values.
	DimensionValues(ctx context.Context, customerID int64, name string, limit int) ([]string, error)
}

type aggregatorRepository struct {
	db *pgxpool.Pool
}

func NewAggregatorRepository(db *pgxpool.Pool) AggregatorRepository {
	return &aggregatorRepository{db: db}
}

func (r *aggregatorRepository) Create(ctx context.Context, aggregator *models.Aggregator) error {
	query := `
		INSERT INTO llm_meter.aggregators (name, type, customer_id, metric_type)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (name, customer_id) DO NOTHING
		RETURNING id
	`
	err := r.db.QueryRow(ctx, query, aggregator.Name, aggregator.Type, aggregator.CustomerID, aggregator.MetricType).Scan(&aggregator.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("failed to create aggregator: %w", err)
	}
	return nil
}

func (r *aggregatorRepository) CreateBulk(ctx context.Context, aggregators []*models.Aggregator) error {
	if len(aggregators) == 0 {
		return nil
	}

	query := `
		INSERT INTO llm_meter.aggregators (name, type, customer_id, metric_type)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (name, customer_id) DO NOTHING
		RETURNING id
	`

	batch := &pgx.Batch{}
	for _, aggregator := range aggregators {
		batch.Queue(query, aggregator.Name, aggregator.Type, aggregator.CustomerID, aggregator.MetricType)
	}

	results := r.db.SendBatch(ctx, batch)
	defer results.Close()

	for i := range aggregators {
		var id int64
		err := results.QueryRow().Scan(&id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return fmt.Errorf("failed to create aggregator in bulk: %w", err)
		}
		aggregators[i].ID = id
	}

	return nil
}

func (r *aggregatorRepository) GetPossibleValues(ctx context.Context, customerID int64, dimension string) ([]string, error) {
	query := `
		SELECT possible_values 
		FROM llm_meter.aggregators
		WHERE customer_id = $1 AND name = $2
	`

	var possibleValues []string
	err := r.db.QueryRow(ctx, query, customerID, dimension).Scan(&possibleValues)
	if err != nil {
		if err == pgx.ErrNoRows {
			return []string{}, nil
		}
		return nil, fmt.Errorf("failed to get possible values for dimension %s: %w", dimension, err)
	}

	return possibleValues, nil
}

func (r *aggregatorRepository) GetAll(ctx context.Context, customerID int64) ([]*models.Aggregator, error) {
	query := `
		SELECT id, name, display_name, type, customer_id, metric_type
		FROM llm_meter.aggregators
		WHERE customer_id = $1
		ORDER BY id
	`
	rows, err := r.db.Query(ctx, query, customerID)
	if err != nil {
		return nil, fmt.Errorf("failed to get all aggregators: %w", err)
	}
	defer rows.Close()

	var aggregators []*models.Aggregator
	for rows.Next() {
		var aggregator models.Aggregator
		err := rows.Scan(&aggregator.ID, &aggregator.Name, &aggregator.DisplayName, &aggregator.Type, &aggregator.CustomerID, &aggregator.MetricType)
		if err != nil {
			return nil, fmt.Errorf("failed to scan aggregator: %w", err)
		}
		aggregators = append(aggregators, &aggregator)
	}
	return aggregators, nil
}

func (r *aggregatorRepository) DimensionValues(ctx context.Context, customerID int64, name string, limit int) ([]string, error) {
	query := `
		SELECT v FROM (
			SELECT ca.aggregator_value AS v
			FROM llm_meter.daily_cost_aggregations ca
			WHERE ca.customer_id = $1::bigint
			  AND ca.aggregator_name = $2::text
			  AND ca.date >= (NOW() AT TIME ZONE 'UTC')::date - 89
			UNION
			SELECT unnest(a.possible_values)
			FROM llm_meter.aggregators a
			WHERE a.customer_id = $1::bigint AND a.name = $2::text
		) s
		WHERE v IS NOT NULL AND v <> ''
		ORDER BY v
		LIMIT $3
	`
	rows, err := r.db.Query(ctx, query, customerID, name, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to query dimension values: %w", err)
	}
	defer rows.Close()

	values := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("failed to scan dimension value: %w", err)
		}
		values = append(values, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating dimension values: %w", err)
	}
	return values, nil
}
