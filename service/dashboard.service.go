package service

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

var (
	errWidgetPositionTaken = apperr.Conflict("a widget already exists at this position")
	errWidgetNotFound      = apperr.NotFound("Widget not found")
	errDimensionNotFound   = apperr.NotFound("Dimension not found")
)

const maxDimensionValues = 500

type DashboardService interface {
	GetTotalCostTimeseries(ctx context.Context, customerID int64, req *dtos.TotalCostTimeseriesRequest) (*dtos.TotalCostTimeseriesResponse, error)
	GetLLMModels(ctx context.Context, customerID int64) (*dtos.GetLLMModelsResponse, error)
	GetAggregators(ctx context.Context, customerID int64) (*dtos.GetAggregatorsResponse, error)
	// GetAggregatorValues lists the known values of one of the customer's aggregators.
	GetAggregatorValues(ctx context.Context, customerID int64, name string) (*dtos.GetAggregatorValuesResponse, error)
	GetWidgets(ctx context.Context, customerID int64) (*dtos.GetWidgetsResponse, error)
	CreateWidget(ctx context.Context, customerID int64, req *dtos.CreateWidgetRequest) (*dtos.CreateWidgetResponse, error)
	DeleteWidget(ctx context.Context, customerID int64, id int64) error
	// GetWidgetData builds a saved widget's data for start..end (inclusive UTC days).
	GetWidgetData(ctx context.Context, customerID int64, id int64, start, end string) (dtos.WidgetResponse, error)
	GetUnpricedModels(ctx context.Context, customerID int64, start, end string) (*dtos.GetUnpricedModelsResponse, error)
}

type dashboardService struct {
	widgets                   *WidgetStrategyRegistry
	dashboardWidgetRepository repository.DashboardWidgetRepository
	aggregatorRepository      repository.AggregatorRepository
	llmModelRepository        repository.LLMModelRepository
	usageEventRepository      repository.UsageEventRepository
}

func NewDashboardService(
	widgets *WidgetStrategyRegistry,
	dashboardWidgetRepository repository.DashboardWidgetRepository,
	aggregatorRepository repository.AggregatorRepository,
	llmModelRepository repository.LLMModelRepository,
	usageEventRepository repository.UsageEventRepository,
) DashboardService {
	return &dashboardService{
		widgets:                   widgets,
		dashboardWidgetRepository: dashboardWidgetRepository,
		aggregatorRepository:      aggregatorRepository,
		llmModelRepository:        llmModelRepository,
		usageEventRepository:      usageEventRepository,
	}
}

func (s *dashboardService) GetTotalCostTimeseries(ctx context.Context, customerID int64, req *dtos.TotalCostTimeseriesRequest) (*dtos.TotalCostTimeseriesResponse, error) {
	return buildWidget[*dtos.TotalCostTimeseriesResponse](ctx, s.widgets, WidgetKindTotalCostChart, WidgetTypeTotalCostTimeseries, WidgetQuery{
		CustomerID: customerID,
		StartDate:  req.StartDate,
		EndDate:    req.EndDate,
	})
}

func (s *dashboardService) GetWidgets(ctx context.Context, customerID int64) (*dtos.GetWidgetsResponse, error) {
	widgets, err := s.dashboardWidgetRepository.GetAll(ctx, customerID)
	if err != nil {
		return nil, fmt.Errorf("failed to get dashboard widgets: %w", err)
	}

	response := dtos.GetWidgetsResponse{Widgets: make([]models.DashboardWidget, len(widgets))}
	for i, w := range widgets {
		response.Widgets[i] = *w
	}
	return &response, nil
}

func (s *dashboardService) CreateWidget(ctx context.Context, customerID int64, req *dtos.CreateWidgetRequest) (*dtos.CreateWidgetResponse, error) {
	settings, err := s.widgets.ValidateNewWidget(req.Kind, req.Type, req.Settings)
	if err != nil {
		return nil, err
	}
	widget := &models.DashboardWidget{
		CustomerID: customerID,
		Kind:       req.Kind,
		Type:       req.Type,
		Name:       req.Name,
		Settings:   settings,
	}
	if err := s.dashboardWidgetRepository.Create(ctx, widget, req.Index); err != nil {
		return nil, createError(err, errWidgetPositionTaken, "failed to create dashboard widget")
	}
	return &dtos.CreateWidgetResponse{Widget: *widget}, nil
}

func (s *dashboardService) DeleteWidget(ctx context.Context, customerID int64, id int64) error {
	return deleteError(s.dashboardWidgetRepository.Delete(ctx, id, customerID), errWidgetNotFound)
}

func (s *dashboardService) GetWidgetData(ctx context.Context, customerID int64, id int64, start, end string) (dtos.WidgetResponse, error) {
	widget, err := s.dashboardWidgetRepository.Get(ctx, id, customerID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, errWidgetNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.widgets.Build(ctx, widget.Kind, widget.Type, WidgetQuery{
		CustomerID: customerID,
		StartDate:  start,
		EndDate:    end,
		Settings:   widget.Settings,
	})
}

func (s *dashboardService) GetLLMModels(ctx context.Context, customerID int64) (*dtos.GetLLMModelsResponse, error) {
	llmModels, err := s.llmModelRepository.ListCurrent(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get llm models: %w", err)
	}

	var response dtos.GetLLMModelsResponse
	response.Models = make([]models.LLMModel, len(llmModels))
	for i, llmModel := range llmModels {
		response.Models[i] = *llmModel
	}
	return &response, nil
}

func (s *dashboardService) GetAggregators(ctx context.Context, customerID int64) (*dtos.GetAggregatorsResponse, error) {
	aggregators, err := s.aggregatorRepository.GetAll(ctx, customerID)
	if err != nil {
		return nil, fmt.Errorf("failed to get aggregators: %w", err)
	}

	var response dtos.GetAggregatorsResponse
	response.Aggregators = make([]models.Aggregator, len(aggregators))
	for i, aggregator := range aggregators {
		response.Aggregators[i] = *aggregator
	}
	return &response, nil
}

func (s *dashboardService) GetAggregatorValues(ctx context.Context, customerID int64, name string) (*dtos.GetAggregatorValuesResponse, error) {
	aggregators, err := s.aggregatorRepository.GetAll(ctx, customerID)
	if err != nil {
		return nil, fmt.Errorf("failed to get aggregators: %w", err)
	}
	if !slices.ContainsFunc(aggregators, func(a *models.Aggregator) bool { return a.Name == name }) {
		return nil, errDimensionNotFound
	}

	values, err := s.aggregatorRepository.DimensionValues(ctx, customerID, name, maxDimensionValues)
	if err != nil {
		return nil, fmt.Errorf("failed to get aggregator values: %w", err)
	}
	return &dtos.GetAggregatorValuesResponse{Values: values}, nil
}

// createError maps a unique-position conflict to conflictErr and wraps anything else.
func createError(err error, conflictErr *apperr.Error, context string) error {
	if errors.Is(err, repository.ErrConflict) {
		return conflictErr.Wrap(err)
	}
	return fmt.Errorf("%s: %w", context, err)
}

// deleteError maps a missing row to notFoundErr; nil stays nil.
func deleteError(err error, notFoundErr *apperr.Error) error {
	if errors.Is(err, repository.ErrNotFound) {
		return notFoundErr
	}
	return err
}

func (s *dashboardService) GetUnpricedModels(ctx context.Context, customerID int64, start, end string) (*dtos.GetUnpricedModelsResponse, error) {
	unpriced, err := s.usageEventRepository.ListUnpricedModels(ctx, customerID, start, end)
	if err != nil {
		return nil, fmt.Errorf("failed to get unpriced models: %w", err)
	}
	return &dtos.GetUnpricedModelsResponse{UnpricedModels: unpriced}, nil
}
