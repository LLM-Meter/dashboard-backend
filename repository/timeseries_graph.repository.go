package repository

import (
	"context"
	"fmt"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/jackc/pgx/v5/pgxpool"
)

type TimeseriesGraphRepository interface {
	Create(ctx context.Context, graph *models.TimeseriesGraph) error
	GetAll(ctx context.Context, customerID int64) ([]*models.TimeseriesGraph, error)
	Delete(ctx context.Context, id int64, customerID int64) error
}

type timeseriesGraphRepository struct {
	db *pgxpool.Pool
}

func NewTimeseriesGraphRepository(db *pgxpool.Pool) TimeseriesGraphRepository {
	return &timeseriesGraphRepository{db: db}
}

func (r *timeseriesGraphRepository) Create(ctx context.Context, graph *models.TimeseriesGraph) error {
	query := `
		INSERT INTO llm_meter.timeseries_graphs (customer_id, graph_name, group_by_dimension, index, created_at, updated_at)
		VALUES ($1, $2, $3, $4, NOW(), NOW())
		RETURNING id, created_at, updated_at
	`
	err := r.db.QueryRow(ctx, query,
		graph.CustomerID,
		graph.GraphName,
		graph.GroupByDimension,
		graph.Index,
	).Scan(&graph.ID, &graph.CreatedAt, &graph.UpdatedAt)
	if err != nil {
		return fmt.Errorf("failed to create timeseries graph: %w", err)
	}
	return nil
}

func (r *timeseriesGraphRepository) GetAll(ctx context.Context, customerID int64) ([]*models.TimeseriesGraph, error) {
	query := `
		SELECT id, customer_id, graph_name, group_by_dimension, index, created_at, updated_at
		FROM llm_meter.timeseries_graphs
		WHERE customer_id = $1
		ORDER BY index ASC
	`
	rows, err := r.db.Query(ctx, query, customerID)
	if err != nil {
		return nil, fmt.Errorf("failed to get timeseries graphs: %w", err)
	}
	defer rows.Close()

	var graphs []*models.TimeseriesGraph
	for rows.Next() {
		var graph models.TimeseriesGraph
		err := rows.Scan(
			&graph.ID,
			&graph.CustomerID,
			&graph.GraphName,
			&graph.GroupByDimension,
			&graph.Index,
			&graph.CreatedAt,
			&graph.UpdatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan timeseries graph: %w", err)
		}
		graphs = append(graphs, &graph)
	}
	return graphs, nil
}

func (r *timeseriesGraphRepository) Delete(ctx context.Context, id int64, customerID int64) error {
	query := `DELETE FROM llm_meter.timeseries_graphs WHERE id = $1 AND customer_id = $2`
	result, err := r.db.Exec(ctx, query, id, customerID)
	if err != nil {
		return fmt.Errorf("failed to delete timeseries graph: %w", err)
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("timeseries graph not found")
	}
	return nil
}
