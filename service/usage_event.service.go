package service

import (
	"context"
	"fmt"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

type UsageEventService interface {
	CreateEvent(ctx context.Context, event *models.UsageEvent) error
}

type usageEventService struct {
	repo           repository.UsageEventRepository
	aggregatorRepo repository.AggregatorRepository
	llmModelRepo   repository.LLMModelRepository
}

func NewUsageEventService(
	repo repository.UsageEventRepository,
	aggregatorRepo repository.AggregatorRepository,
	llmModelRepo repository.LLMModelRepository,
) UsageEventService {
	return &usageEventService{
		repo:           repo,
		aggregatorRepo: aggregatorRepo,
		llmModelRepo:   llmModelRepo,
	}
}

func (s *usageEventService) CreateEvent(ctx context.Context, event *models.UsageEvent) error {
	llmModel, err := s.llmModelRepo.GetModelInfo(ctx, event.Model, *event.ProviderID)
	if err != nil {
		return fmt.Errorf("failed to get model info: %w", err)
	}

	if llmModel == nil {
		return fmt.Errorf("model %s is not supported", event.Model)
	}

	aggregatorMap := event.Aggregators
	aggregators := make([]*models.Aggregator, 0, len(aggregatorMap))
	for key := range aggregatorMap {
		aggregator := &models.Aggregator{
			Name:       key,
			Type:       models.AggregatorTypeMetric,
			CustomerID: &event.CustomerID,
		}
		aggregators = append(aggregators, aggregator)
	}
	modelAggregator := &models.Aggregator{
		Name:       event.Model,
		Type:       models.AggregatorTypeModel,
		CustomerID: &event.CustomerID,
	}
	aggregators = append(aggregators, modelAggregator)

	err = s.aggregatorRepo.CreateBulk(ctx, aggregators)
	if err != nil {
		return fmt.Errorf("failed to create aggregators: %w", err)
	}
	event.Aggregators[event.Model] = llmModel.Model

	return s.repo.Create(ctx, event)
}
