package repository

import (
	"context"
	"fmt"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/jackc/pgx/v5/pgxpool"
)

type OverviewCardRepository interface {
	Create(ctx context.Context, card *models.OverviewCard) error
	GetAll(ctx context.Context, customerID int64) ([]*models.OverviewCard, error)
	Delete(ctx context.Context, id int64, customerID int64) error
}

type overviewCardRepository struct {
	db *pgxpool.Pool
}

func NewOverviewCardRepository(db *pgxpool.Pool) OverviewCardRepository {
	return &overviewCardRepository{db: db}
}

func (r *overviewCardRepository) Create(ctx context.Context, card *models.OverviewCard) error {
	query := `
		INSERT INTO llm_meter.overview_cards (customer_id, card_type, card_name, group_by_dimension, index, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, NOW(), NOW())
		RETURNING id, created_at, updated_at
	`
	err := r.db.QueryRow(ctx, query,
		card.CustomerID,
		card.CardType,
		card.CardName,
		card.GroupByDimension,
		card.Index,
	).Scan(&card.ID, &card.CreatedAt, &card.UpdatedAt)
	if err != nil {
		return fmt.Errorf("failed to create overview card: %w", err)
	}
	return nil
}

func (r *overviewCardRepository) GetAll(ctx context.Context, customerID int64) ([]*models.OverviewCard, error) {
	query := `
		SELECT id, customer_id, card_type, card_name, group_by_dimension, index, created_at, updated_at
		FROM llm_meter.overview_cards
		WHERE customer_id = $1
		ORDER BY index ASC
	`
	rows, err := r.db.Query(ctx, query, customerID)
	if err != nil {
		return nil, fmt.Errorf("failed to get overview cards: %w", err)
	}
	defer rows.Close()

	var cards []*models.OverviewCard
	for rows.Next() {
		var card models.OverviewCard
		err := rows.Scan(
			&card.ID,
			&card.CustomerID,
			&card.CardType,
			&card.CardName,
			&card.GroupByDimension,
			&card.Index,
			&card.CreatedAt,
			&card.UpdatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan overview card: %w", err)
		}
		cards = append(cards, &card)
	}
	return cards, nil
}

func (r *overviewCardRepository) Delete(ctx context.Context, id int64, customerID int64) error {
	query := `DELETE FROM llm_meter.overview_cards WHERE id = $1 AND customer_id = $2`
	result, err := r.db.Exec(ctx, query, id, customerID)
	if err != nil {
		return fmt.Errorf("failed to delete overview card: %w", err)
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("overview card not found")
	}
	return nil
}
