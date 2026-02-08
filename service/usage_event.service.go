package service

import (
	"context"
	"fmt"

	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

type UsageEventService interface {
	CreateEvent(ctx context.Context, customerID int64, req *dtos.CreateUsageEventRequest) error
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

func (s *usageEventService) CreateEvent(
	ctx context.Context,
	customerID int64,
	req *dtos.CreateUsageEventRequest,
) error {
	llmModel, err := s.llmModelRepo.GetModelInfo(ctx, req.Model, req.ProviderID)
	if err != nil {
		return fmt.Errorf("failed to get model info: %w", err)
	}

	if llmModel == nil {
		return fmt.Errorf("model %s is not supported", req.Model)
	}

	aggregatorMap := req.Aggregators
	type AggregatorValue struct {
		*models.Aggregator
		Value string `json:"value"`
	}
	aggregatorValues := make([]AggregatorValue, 0, len(aggregatorMap))
	for key := range aggregatorMap {
		aggregator := &models.Aggregator{
			Name:       key,
			Type:       models.AggregatorTypeMetric,
			CustomerID: &customerID,
			MetricType: aggregatorMap[key].MetricType,
		}
		aggregatorValues = append(aggregatorValues, AggregatorValue{Aggregator: aggregator, Value: aggregatorMap[key].Value})
	}
	modelMetricType := string(models.AggregatorTypeModel)
	modelAggregator := &models.Aggregator{
		Name:       string(models.AggregatorTypeModel),
		Type:       models.AggregatorTypeModel,
		CustomerID: &customerID,
		MetricType: &modelMetricType,
	}
	modelAggregatorValue := AggregatorValue{
		Aggregator: modelAggregator,
		Value:      req.Model,
	}
	aggregatorValues = append(aggregatorValues, modelAggregatorValue)

	providerMetricType := string(models.AggregatorTypeProvider)
	providerAggregator := &models.Aggregator{
		Name:       string(models.AggregatorTypeProvider),
		Type:       models.AggregatorTypeProvider,
		CustomerID: &customerID,
		MetricType: &providerMetricType,
	}
	providerAggregatorValue := AggregatorValue{
		Aggregator: providerAggregator,
		Value:      req.ProviderID,
	}
	aggregatorValues = append(aggregatorValues, providerAggregatorValue)

	aggregators := make([]*models.Aggregator, 0, len(aggregatorValues))
	for _, aggregatorValue := range aggregatorValues {
		aggregators = append(aggregators, aggregatorValue.Aggregator)
	}
	err = s.aggregatorRepo.CreateBulk(ctx, aggregators)
	if err != nil {
		return fmt.Errorf("failed to create aggregators: %w", err)
	}

	aggregatorsMap := make(map[string]string)
	for _, aggregatorValue := range aggregatorValues {
		aggregatorsMap[aggregatorValue.Name] = aggregatorValue.Value
	}

	return s.repo.Create(ctx, &models.UsageEvent{
		Timestamp:    req.Timestamp,
		Model:        req.Model,
		ProviderID:   &req.ProviderID,
		CustomerID:   customerID,
		InputTokens:  req.InputTokens,
		OutputTokens: req.OutputTokens,
		Currency:     req.Currency,
		Aggregators:  aggregatorsMap,
	})
}
