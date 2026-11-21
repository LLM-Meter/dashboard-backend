package repository

import (
	"context"
	"fmt"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/jackc/pgx/v5/pgxpool"
)

type TopCostByDimensionGraphRepository interface {
	Create(ctx context.Context, graph *models.TopCostByDimensionGraph) error
	GetAll(ctx context.Context, customerID int64) ([]*models.TopCostByDimensionGraph, error)
	Delete(ctx context.Context, id int64, customerID int64) error
}

type topCostByDimensionGraphRepository struct {
	db *pgxpool.Pool
}

func NewTopCostByDimensionGraphRepository(db *pgxpool.Pool) TopCostByDimensionGraphRepository {
	return &topCostByDimensionGraphRepository{db: db}
}

func (r *topCostByDimensionGraphRepository) Create(ctx context.Context, graph *models.TopCostByDimensionGraph) error {
	query := `
		INSERT INTO llm_meter.top_cost_by_dimension_graphs (customer_id, graph_name, group_by_dimension, index, created_at, updated_at)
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
		return fmt.Errorf("failed to create top cost by dimension graph: %w", err)
	}
	return nil
}

func (r *topCostByDimensionGraphRepository) GetAll(ctx context.Context, customerID int64) ([]*models.TopCostByDimensionGraph, error) {
	query := `
		SELECT id, customer_id, graph_name, group_by_dimension, index, created_at, updated_at
		FROM llm_meter.top_cost_by_dimension_graphs
		WHERE customer_id = $1
		ORDER BY index ASC
	`
	rows, err := r.db.Query(ctx, query, customerID)
	if err != nil {
		return nil, fmt.Errorf("failed to get top cost by dimension graphs: %w", err)
	}
	defer rows.Close()

	var graphs []*models.TopCostByDimensionGraph
	for rows.Next() {
		var graph models.TopCostByDimensionGraph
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
			return nil, fmt.Errorf("failed to scan top cost by dimension graph: %w", err)
		}
		graphs = append(graphs, &graph)
	}
	return graphs, nil
}

func (r *topCostByDimensionGraphRepository) Delete(ctx context.Context, id int64, customerID int64) error {
	query := `DELETE FROM llm_meter.top_cost_by_dimension_graphs WHERE id = $1 AND customer_id = $2`
	result, err := r.db.Exec(ctx, query, id, customerID)
	if err != nil {
		return fmt.Errorf("failed to delete top cost by dimension graph: %w", err)
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("top cost by dimension graph not found")
	}
	return nil
}
