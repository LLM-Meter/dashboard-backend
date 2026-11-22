package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// CostQueryRepository reads the dashboard's cost reports from daily_cost_aggregations.
// Dates are inclusive YYYY-MM-DD strings. The "previous period" used for deltas is the
// same number of days immediately before startDate; a delta is nil when that period
// had no cost.
type CostQueryRepository interface {
	// TopDimensionValues returns the five costliest values of dimension.
	TopDimensionValues(ctx context.Context, customerID int64, startDate, endDate, dimension string) ([]DimensionValueCost, error)
	// ProviderSummary returns a provider's total plus a per-model breakdown restricted to
	// models llm_model lists for that provider, costliest first.
	ProviderSummary(ctx context.Context, customerID int64, startDate, endDate, provider string) (ProviderCostSummary, error)
	// DailyTotals returns one row per day (zero-filled) summing aggregatorName's rows.
	DailyTotals(ctx context.Context, customerID int64, startDate, endDate, aggregatorName string) ([]DailyCost, error)
	// DailyByDimension returns per-day cost per dimension value, ordered by date. Days
	// without data appear once with a nil Value.
	DailyByDimension(ctx context.Context, customerID int64, startDate, endDate, dimension string) ([]DailyDimensionCost, error)
	// TotalsByDimension returns total cost per dimension value, costliest first.
	TotalsByDimension(ctx context.Context, customerID int64, startDate, endDate, dimension string) ([]DimensionTotal, error)
	// SumCost returns the cost summed over aggregatorName's rows in [startDate, endDate],
	// restricted to aggregatorValue when it is non-nil.
	SumCost(ctx context.Context, customerID int64, startDate, endDate, aggregatorName string, aggregatorValue *string) (float64, error)
}

type DimensionValueCost struct {
	Value string
	Cost  float64
	Delta *float64
}

type ModelCost struct {
	Model string
	Cost  float64
	Delta *float64
}

type ProviderCostSummary struct {
	TotalCost float64
	Delta     *float64
	Models    []ModelCost
}

type DailyCost struct {
	Date string
	Cost float64
}

type DailyDimensionCost struct {
	Date  string
	Value *string
	Cost  float64
}

type DimensionTotal struct {
	Value string
	Cost  float64
}

type costQueryRepository struct {
	db *pgxpool.Pool
}

func NewCostQueryRepository(db *pgxpool.Pool) CostQueryRepository {
	return &costQueryRepository{db: db}
}

func (r *costQueryRepository) TopDimensionValues(ctx context.Context, customerID int64, startDate, endDate, dimension string) ([]DimensionValueCost, error) {
	query := `
		WITH vars AS (
			SELECT $1::date AS start_date, $2::date AS end_date, $3::bigint AS customer_id, $4::text AS dimension_name
		),
		cur AS (
			SELECT ca.aggregator_value AS dimension, SUM(ca.cost) AS cost
			FROM llm_meter.daily_cost_aggregations ca, vars
			WHERE ca.customer_id = vars.customer_id
			  AND ca.aggregator_name = vars.dimension_name
			  AND ca.aggregator_name <> 'provider'
			  AND ca.date BETWEEN vars.start_date AND vars.end_date
			GROUP BY ca.aggregator_value
		),
		prev AS (
			SELECT ca.aggregator_value AS dimension, SUM(ca.cost) AS cost
			FROM llm_meter.daily_cost_aggregations ca, vars
			WHERE ca.customer_id = vars.customer_id
			  AND ca.aggregator_name = vars.dimension_name
			  AND ca.aggregator_name <> 'provider'
			  AND ca.date BETWEEN vars.start_date - (vars.end_date - vars.start_date) - 1
			                  AND vars.start_date - 1
			GROUP BY ca.aggregator_value
		)
		SELECT cur.dimension,
		       cur.cost::float8,
		       (CASE WHEN prev.cost IS NULL OR prev.cost = 0 THEN NULL
		             ELSE (cur.cost - prev.cost) / prev.cost END)::float8
		FROM cur LEFT JOIN prev ON prev.dimension = cur.dimension
		ORDER BY cur.cost DESC, cur.dimension
		LIMIT 5
	`
	rows, err := r.db.Query(ctx, query, startDate, endDate, customerID, dimension)
	if err != nil {
		return nil, fmt.Errorf("failed to query top dimension values: %w", err)
	}
	defer rows.Close()

	var result []DimensionValueCost
	for rows.Next() {
		var row DimensionValueCost
		if err := rows.Scan(&row.Value, &row.Cost, &row.Delta); err != nil {
			return nil, fmt.Errorf("failed to scan dimension row: %w", err)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating dimension rows: %w", err)
	}
	return result, nil
}

func (r *costQueryRepository) ProviderSummary(ctx context.Context, customerID int64, startDate, endDate, provider string) (ProviderCostSummary, error) {
	query := `
		WITH vars AS (
			SELECT $1::date AS start_date, $2::date AS end_date, $3::bigint AS customer_id, $4::text AS provider
		),
		cur AS (
			SELECT ca.aggregator_name, ca.aggregator_value, ca.cost
			FROM llm_meter.daily_cost_aggregations ca, vars
			WHERE ca.customer_id = vars.customer_id
			  AND ca.aggregator_name IN ('provider', 'model')
			  AND ca.date BETWEEN vars.start_date AND vars.end_date
		),
		prev AS (
			SELECT ca.aggregator_name, ca.aggregator_value, ca.cost
			FROM llm_meter.daily_cost_aggregations ca, vars
			WHERE ca.customer_id = vars.customer_id
			  AND ca.aggregator_name IN ('provider', 'model')
			  AND ca.date BETWEEN vars.start_date - (vars.end_date - vars.start_date) - 1
			                  AND vars.start_date - 1
		),
		provider_models AS (
			SELECT DISTINCT lm.model FROM llm_meter.llm_model lm, vars WHERE lm.provider = vars.provider
		),
		total_cur AS (
			SELECT COALESCE(SUM(cost), 0) AS total FROM cur, vars
			WHERE aggregator_name = 'provider' AND aggregator_value = vars.provider
		),
		total_prev AS (
			SELECT SUM(cost) AS total FROM prev, vars
			WHERE aggregator_name = 'provider' AND aggregator_value = vars.provider
		),
		model_cur AS (
			SELECT aggregator_value AS model, SUM(cost) AS cost FROM cur
			WHERE aggregator_name = 'model' AND aggregator_value IN (SELECT model FROM provider_models)
			GROUP BY aggregator_value
		),
		model_prev AS (
			SELECT aggregator_value AS model, SUM(cost) AS cost FROM prev
			WHERE aggregator_name = 'model' AND aggregator_value IN (SELECT model FROM provider_models)
			GROUP BY aggregator_value
		),
		model_delta AS (
			SELECT c.model, c.cost,
			       CASE WHEN p.cost IS NULL OR p.cost = 0 THEN NULL ELSE (c.cost - p.cost) / p.cost END AS delta
			FROM model_cur c LEFT JOIN model_prev p ON p.model = c.model
		)
		SELECT t.total::float8,
		       (CASE WHEN tp.total IS NULL OR tp.total = 0 THEN NULL ELSE (t.total - tp.total) / tp.total END)::float8,
		       m.model,
		       m.cost::float8,
		       m.delta::float8
		FROM total_cur t
		CROSS JOIN total_prev tp
		LEFT JOIN model_delta m ON TRUE
		ORDER BY m.cost DESC NULLS LAST, m.model
	`
	rows, err := r.db.Query(ctx, query, startDate, endDate, customerID, provider)
	if err != nil {
		return ProviderCostSummary{}, fmt.Errorf("failed to query provider summary: %w", err)
	}
	defer rows.Close()

	summary := ProviderCostSummary{Models: []ModelCost{}}
	for rows.Next() {
		var (
			model *string
			cost  *float64
			delta *float64
		)
		if err := rows.Scan(&summary.TotalCost, &summary.Delta, &model, &cost, &delta); err != nil {
			return ProviderCostSummary{}, fmt.Errorf("failed to scan provider row: %w", err)
		}
		if model == nil {
			continue
		}
		row := ModelCost{Model: *model, Delta: delta}
		if cost != nil {
			row.Cost = *cost
		}
		summary.Models = append(summary.Models, row)
	}
	if err := rows.Err(); err != nil {
		return ProviderCostSummary{}, fmt.Errorf("error iterating provider rows: %w", err)
	}
	return summary, nil
}

func (r *costQueryRepository) DailyTotals(ctx context.Context, customerID int64, startDate, endDate, aggregatorName string) ([]DailyCost, error) {
	query := `
		SELECT d.day::date AS date,
		       COALESCE(SUM(ca.cost), 0)::float8 AS total_cost
		FROM generate_series($1::date, $2::date, interval '1 day') AS d(day)
		LEFT JOIN llm_meter.daily_cost_aggregations ca
		       ON ca.date = d.day::date
		      AND ca.customer_id = $3::bigint
		      AND ca.aggregator_name = $4::text
		GROUP BY d.day
		ORDER BY d.day
	`
	rows, err := r.db.Query(ctx, query, startDate, endDate, customerID, aggregatorName)
	if err != nil {
		return nil, fmt.Errorf("failed to query daily totals: %w", err)
	}
	defer rows.Close()

	result := []DailyCost{}
	for rows.Next() {
		var (
			date time.Time
			row  DailyCost
		)
		if err := rows.Scan(&date, &row.Cost); err != nil {
			return nil, fmt.Errorf("failed to scan daily total row: %w", err)
		}
		row.Date = date.Format(time.DateOnly)
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating daily total rows: %w", err)
	}
	return result, nil
}

func (r *costQueryRepository) DailyByDimension(ctx context.Context, customerID int64, startDate, endDate, dimension string) ([]DailyDimensionCost, error) {
	query := `
		SELECT d.day::date AS date,
		       ca.aggregator_value AS dimension_value,
		       COALESCE(SUM(ca.cost), 0)::float8 AS cost
		FROM generate_series($1::date, $2::date, interval '1 day') AS d(day)
		LEFT JOIN llm_meter.daily_cost_aggregations ca
		       ON ca.date = d.day::date
		      AND ca.customer_id = $3::bigint
		      AND ca.aggregator_name = $4::text
		GROUP BY d.day, ca.aggregator_value
		ORDER BY d.day, ca.aggregator_value
	`
	rows, err := r.db.Query(ctx, query, startDate, endDate, customerID, dimension)
	if err != nil {
		return nil, fmt.Errorf("failed to query daily cost by dimension: %w", err)
	}
	defer rows.Close()

	var result []DailyDimensionCost
	for rows.Next() {
		var (
			date time.Time
			row  DailyDimensionCost
		)
		if err := rows.Scan(&date, &row.Value, &row.Cost); err != nil {
			return nil, fmt.Errorf("failed to scan daily cost by dimension row: %w", err)
		}
		row.Date = date.Format(time.DateOnly)
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating daily cost by dimension rows: %w", err)
	}
	return result, nil
}

func (r *costQueryRepository) TotalsByDimension(ctx context.Context, customerID int64, startDate, endDate, dimension string) ([]DimensionTotal, error) {
	query := `
		SELECT ca.aggregator_value AS dimension_value,
		       COALESCE(SUM(ca.cost), 0)::float8 AS total_cost
		FROM llm_meter.daily_cost_aggregations ca
		WHERE ca.customer_id = $1::bigint
		  AND ca.aggregator_name = $2::text
		  AND ca.date BETWEEN $3::date AND $4::date
		GROUP BY ca.aggregator_value
		ORDER BY total_cost DESC, ca.aggregator_value
	`
	rows, err := r.db.Query(ctx, query, customerID, dimension, startDate, endDate)
	if err != nil {
		return nil, fmt.Errorf("failed to query totals by dimension: %w", err)
	}
	defer rows.Close()

	var result []DimensionTotal
	for rows.Next() {
		var row DimensionTotal
		if err := rows.Scan(&row.Value, &row.Cost); err != nil {
			return nil, fmt.Errorf("failed to scan total by dimension row: %w", err)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating totals by dimension rows: %w", err)
	}
	return result, nil
}

func (r *costQueryRepository) SumCost(ctx context.Context, customerID int64, startDate, endDate, aggregatorName string, aggregatorValue *string) (float64, error) {
	query := `
		SELECT COALESCE(SUM(ca.cost), 0)::float8
		FROM llm_meter.daily_cost_aggregations ca
		WHERE ca.customer_id = $1::bigint
		  AND ca.aggregator_name = $2::text
		  AND ($3::text IS NULL OR ca.aggregator_value = $3::text)
		  AND ca.date BETWEEN $4::date AND $5::date
	`
	var total float64
	if err := r.db.QueryRow(ctx, query, customerID, aggregatorName, aggregatorValue, startDate, endDate).Scan(&total); err != nil {
		return 0, fmt.Errorf("failed to sum cost: %w", err)
	}
	return total, nil
}
