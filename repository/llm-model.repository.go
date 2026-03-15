package repository

import (
	"context"
	"fmt"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/jackc/pgx/v5/pgxpool"
)

type LLMModelRepository interface {
	GetModelInfo(ctx context.Context, model string, provider string) (*models.LLMModel, error)
	GetAll(ctx context.Context, customerID int64) ([]*models.LLMModel, error)
}

type llmModelRepository struct {
	db *pgxpool.Pool
}

func NewLLMModelRepository(db *pgxpool.Pool) LLMModelRepository {
	return &llmModelRepository{db: db}
}

func (r *llmModelRepository) GetModelInfo(ctx context.Context, modelName string, provider string) (*models.LLMModel, error) {
	query := `
		SELECT provider, model, input_cost_per_1m, output_cost_per_1m, effective_from, effective_to,
		       provider_display_name, model_display_name
		FROM llm_meter.llm_model WHERE model = $1 AND provider = $2
		LIMIT 1
	`
	var model models.LLMModel
	err := r.db.QueryRow(ctx, query, modelName, provider).Scan(
		&model.Provider, &model.Model, &model.InputCostPer1M, &model.OutputCostPer1M,
		&model.EffectiveFrom, &model.EffectiveTo,
		&model.ProviderDisplayName, &model.ModelDisplayName)
	if err != nil {
		return nil, fmt.Errorf("failed to get model info: %w", err)
	}
	return &model, nil
}

func (r *llmModelRepository) GetAll(ctx context.Context, customerID int64) ([]*models.LLMModel, error) {
	query := `
		SELECT * FROM llm_meter.llm_model
	`
	rows, err := r.db.Query(ctx, query, customerID)
	if err != nil {
		return nil, fmt.Errorf("failed to get all models: %w", err)
	}
	defer rows.Close()

	var llmModels []*models.LLMModel
	for rows.Next() {
		var model models.LLMModel
		err := rows.Scan(&model.Provider, &model.Model, &model.InputCostPer1M, &model.OutputCostPer1M, &model.EffectiveFrom, &model.EffectiveTo, &model.ProviderDisplayName, &model.ModelDisplayName)
		if err != nil {
			return nil, fmt.Errorf("failed to scan model: %w", err)
		}
		llmModels = append(llmModels, &model)
	}
	return llmModels, nil
}
