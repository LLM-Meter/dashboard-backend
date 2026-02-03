package repository

import (
	"context"
	"fmt"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/jackc/pgx/v5/pgxpool"
)

type LLMModelRepository interface {
	GetModelInfo(ctx context.Context, model string, provider string) (*models.LLMModel, error)
}

type llmModelRepository struct {
	db *pgxpool.Pool
}

func NewLLMModelRepository(db *pgxpool.Pool) LLMModelRepository {
	return &llmModelRepository{db: db}
}

func (r *llmModelRepository) GetModelInfo(ctx context.Context, modelName string, provider string) (*models.LLMModel, error) {
	query := `
		SELECT * FROM llm_meter.llm_model WHERE model = $1 AND provider = $2
		LIMIT 1
	`
	var model models.LLMModel
	err := r.db.QueryRow(ctx, query, modelName, provider).Scan(&model.Provider, &model.Model, &model.InputCostPer1M, &model.OutputCostPer1M, &model.EffectiveFrom, &model.EffectiveTo)
	if err != nil {
		return nil, fmt.Errorf("failed to get model info: %w", err)
	}
	return &model, nil
}
