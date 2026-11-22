package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
	"golang.org/x/sync/errgroup"
)

var (
	errCardPositionTaken       = apperr.Conflict("a card already exists at this position")
	errGraphPositionTaken      = apperr.Conflict("a graph already exists at this position")
	errOverviewCardNotFound    = apperr.NotFound("Overview card not found")
	errTimeseriesGraphNotFound = apperr.NotFound("Timeseries graph not found")
	errTopCostGraphNotFound    = apperr.NotFound("Top cost by dimension graph not found")
)

type DashboardService interface {
	GetCostOverview(ctx context.Context, customerID int64, req *dtos.CostOverviewRequest) (*dtos.CostOverviewResponse, error)
	GetTotalCostTimeseries(ctx context.Context, customerID int64, req *dtos.TotalCostTimeseriesRequest) (*dtos.TotalCostTimeseriesResponse, error)
	GetAICostTimeseriesByDimension(ctx context.Context, customerID int64, req *dtos.AICostTimeseriesByDimensionRequest) (*dtos.AICostTimeseriesByDimensionResponse, error)
	GetTotalAICostByDimension(ctx context.Context, customerID int64, req *dtos.TotalAICostByDimensionRequest) (*dtos.TotalAICostByDimensionResponse, error)
	GetLLMModels(ctx context.Context, customerID int64) (*dtos.GetLLMModelsResponse, error)
	GetAggregators(ctx context.Context, customerID int64) (*dtos.GetAggregatorsResponse, error)
	GetOverviewCards(ctx context.Context, customerID int64) (*dtos.GetOverviewCardsResponse, error)
	CreateOverviewCard(ctx context.Context, customerID int64, req *dtos.CreateOverviewCardRequest) (*dtos.CreateOverviewCardResponse, error)
	DeleteOverviewCard(ctx context.Context, customerID int64, id int64) error
	GetTimeseriesGraphs(ctx context.Context, customerID int64) (*dtos.GetTimeseriesGraphsResponse, error)
	CreateTimeseriesGraph(ctx context.Context, customerID int64, req *dtos.CreateTimeseriesGraphRequest) (*dtos.CreateTimeseriesGraphResponse, error)
	DeleteTimeseriesGraph(ctx context.Context, customerID int64, id int64) error
	GetTopCostByDimensionGraphs(ctx context.Context, customerID int64) (*dtos.GetTopCostByDimensionGraphsResponse, error)
	CreateTopCostByDimensionGraph(ctx context.Context, customerID int64, req *dtos.CreateTopCostByDimensionGraphRequest) (*dtos.CreateTopCostByDimensionGraphResponse, error)
	DeleteTopCostByDimensionGraph(ctx context.Context, customerID int64, id int64) error
	GetUnpricedModels(ctx context.Context, customerID int64, start, end string) (*dtos.GetUnpricedModelsResponse, error)
}

type dashboardService struct {
	cardStrategies                    *CardStrategyRegistry
	costQueryRepository               repository.CostQueryRepository
	aggregatorRepository              repository.AggregatorRepository
	llmModelRepository                repository.LLMModelRepository
	overviewCardRepository            repository.OverviewCardRepository
	timeseriesGraphRepository         repository.TimeseriesGraphRepository
	topCostByDimensionGraphRepository repository.TopCostByDimensionGraphRepository
	usageEventRepository              repository.UsageEventRepository
}

func NewDashboardService(
	cardStrategies *CardStrategyRegistry,
	costQueryRepository repository.CostQueryRepository,
	aggregatorRepository repository.AggregatorRepository,
	llmModelRepository repository.LLMModelRepository,
	overviewCardRepository repository.OverviewCardRepository,
	timeseriesGraphRepository repository.TimeseriesGraphRepository,
	topCostByDimensionGraphRepository repository.TopCostByDimensionGraphRepository,
	usageEventRepository repository.UsageEventRepository,
) DashboardService {
	return &dashboardService{
		cardStrategies:                    cardStrategies,
		costQueryRepository:               costQueryRepository,
		aggregatorRepository:              aggregatorRepository,
		llmModelRepository:                llmModelRepository,
		overviewCardRepository:            overviewCardRepository,
		timeseriesGraphRepository:         timeseriesGraphRepository,
		topCostByDimensionGraphRepository: topCostByDimensionGraphRepository,
		usageEventRepository:              usageEventRepository,
	}
}

func (s *dashboardService) GetCostOverview(ctx context.Context, customerID int64, req *dtos.CostOverviewRequest) (*dtos.CostOverviewResponse, error) {
	cards := make([]dtos.CostOverviewCardResponse, len(req.Cards))
	g, ctx := errgroup.WithContext(ctx)
	for i, card := range req.Cards {
		g.Go(func() error {
			strategy, ok := s.cardStrategies.Get(models.OverviewCardType(card.CardType))
			if !ok {
				return fmt.Errorf("invalid card type: %s", card.CardType)
			}
			var err error
			cards[i], err = strategy.Build(ctx, CardQuery{
				CustomerID: customerID,
				StartDate:  req.StartDate,
				EndDate:    req.EndDate,
				Spec:       CostOverviewCardSpec(card),
			})
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	return &dtos.CostOverviewResponse{Cards: cards}, nil
}

// totalCostAggregatorName is the aggregator summed for total spend: every event carries
// exactly one provider tag, so this row set sums to true total spend.
const totalCostAggregatorName = "provider"

func (s *dashboardService) GetTotalCostTimeseries(
	ctx context.Context, customerID int64,
	req *dtos.TotalCostTimeseriesRequest,
) (*dtos.TotalCostTimeseriesResponse, error) {
	days, err := s.costQueryRepository.DailyTotals(ctx, customerID, req.StartDate, req.EndDate, totalCostAggregatorName)
	if err != nil {
		return nil, err
	}

	response := dtos.TotalCostTimeseriesResponse{CostTimeseries: make([]dtos.CostTimeseriesPoint, len(days))}
	for i, day := range days {
		response.CostTimeseries[i] = dtos.CostTimeseriesPoint{Date: day.Date, Cost: day.Cost}
	}
	return &response, nil
}

func (s *dashboardService) GetAICostTimeseriesByDimension(
	ctx context.Context, customerID int64,
	req *dtos.AICostTimeseriesByDimensionRequest,
) (*dtos.AICostTimeseriesByDimensionResponse, error) {
	possibleValues, err := s.aggregatorRepository.GetPossibleValues(ctx, customerID, req.Dimension)
	if err != nil {
		return nil, fmt.Errorf("failed to get possible values for dimension %s: %w", req.Dimension, err)
	}

	rows, err := s.costQueryRepository.DailyByDimension(ctx, customerID, req.StartDate, req.EndDate, req.Dimension)
	if err != nil {
		return nil, err
	}

	response := buildDimensionTimeseries(rows, possibleValues)
	return &response, nil
}

// buildDimensionTimeseries expects rows ordered by date. Every day lists every value in the
// same order: values with data by total cost desc (ties by name), then possibleValues not seen.
func buildDimensionTimeseries(rows []repository.DailyDimensionCost, possibleValues []string) dtos.AICostTimeseriesByDimensionResponse {
	var days []string
	costByDayValue := make(map[string]map[string]float64)
	totalByValue := make(map[string]float64)
	for _, row := range rows {
		if len(days) == 0 || days[len(days)-1] != row.Date {
			days = append(days, row.Date)
			costByDayValue[row.Date] = make(map[string]float64)
		}
		if row.Value == nil {
			continue
		}
		costByDayValue[row.Date][*row.Value] += row.Cost
		totalByValue[*row.Value] += row.Cost
	}

	values := make([]string, 0, len(totalByValue)+len(possibleValues))
	for value := range totalByValue {
		values = append(values, value)
	}
	sort.Slice(values, func(i, j int) bool {
		if totalByValue[values[i]] != totalByValue[values[j]] {
			return totalByValue[values[i]] > totalByValue[values[j]]
		}
		return values[i] < values[j]
	})
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		seen[value] = true
	}
	for _, value := range possibleValues {
		if !seen[value] {
			seen[value] = true
			values = append(values, value)
		}
	}

	response := dtos.AICostTimeseriesByDimensionResponse{
		CostTimeseries: make([]dtos.CostTimeseriesByDimensionDay, 0, len(days)),
	}
	for _, day := range days {
		dayValues := make([]dtos.DimensionValueCost, len(values))
		for i, value := range values {
			dayValues[i] = dtos.DimensionValueCost{DimensionValue: value, Cost: costByDayValue[day][value]}
		}
		response.CostTimeseries = append(response.CostTimeseries, dtos.CostTimeseriesByDimensionDay{
			Date:            day,
			DimensionValues: dayValues,
		})
	}
	return response
}

func (s *dashboardService) GetTotalAICostByDimension(ctx context.Context, customerID int64, req *dtos.TotalAICostByDimensionRequest) (*dtos.TotalAICostByDimensionResponse, error) {
	possibleValues, err := s.aggregatorRepository.GetPossibleValues(ctx, customerID, req.Dimension)
	if err != nil {
		return nil, fmt.Errorf("failed to get possible values for dimension %s: %w", req.Dimension, err)
	}

	totals, err := s.costQueryRepository.TotalsByDimension(ctx, customerID, req.StartDate, req.EndDate, req.Dimension)
	if err != nil {
		return nil, err
	}

	response := dtos.TotalAICostByDimensionResponse{TotalCost: make([]dtos.TotalCostByDimensionRow, 0, len(totals)+len(possibleValues))}
	seen := make(map[string]bool, len(totals))
	for _, total := range totals {
		seen[total.Value] = true
		response.TotalCost = append(response.TotalCost, dtos.TotalCostByDimensionRow{DimensionValue: total.Value, TotalCost: total.Cost})
	}

	for _, value := range possibleValues {
		if !seen[value] {
			seen[value] = true
			response.TotalCost = append(response.TotalCost, dtos.TotalCostByDimensionRow{DimensionValue: value})
		}
	}
	return &response, nil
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

func (s *dashboardService) GetOverviewCards(ctx context.Context, customerID int64) (*dtos.GetOverviewCardsResponse, error) {
	cards, err := s.overviewCardRepository.GetAll(ctx, customerID)
	if err != nil {
		return nil, fmt.Errorf("failed to get overview cards: %w", err)
	}

	var response dtos.GetOverviewCardsResponse
	response.OverviewCards = make([]models.OverviewCard, len(cards))
	for i, card := range cards {
		response.OverviewCards[i] = *card
	}
	return &response, nil
}

func trimmedOrNil(s *string, lower bool) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	if lower {
		v = strings.ToLower(v)
	}
	if v == "" {
		return nil
	}
	return &v
}

// overviewCardSettingFields names card settings as CreateOverviewCardRequest does.
var overviewCardSettingFields = CardSettingFields{
	CardSettingProvider:  "provider_name",
	CardSettingDimension: "group_by_dimension",
}

func (s *dashboardService) validateOverviewCard(req *dtos.CreateOverviewCardRequest) (providerName, groupBy *string, err error) {
	strategy, ok := s.cardStrategies.Get(req.CardType)
	if !ok {
		return nil, nil, apperr.Validation(s.cardStrategies.ValidateType("CardType", req.CardType))
	}
	providerName = trimmedOrNil(req.ProviderName, true)
	groupBy = trimmedOrNil(req.GroupByDimension, false)
	spec := CardSpec{Provider: deref(providerName), Dimension: deref(groupBy)}
	if errs := ValidateCardSettings(strategy, spec, overviewCardSettingFields, "", true); len(errs) > 0 {
		return nil, nil, apperr.Validation(errs)
	}
	return providerName, groupBy, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (s *dashboardService) CreateOverviewCard(ctx context.Context, customerID int64, req *dtos.CreateOverviewCardRequest) (*dtos.CreateOverviewCardResponse, error) {
	providerName, groupBy, err := s.validateOverviewCard(req)
	if err != nil {
		return nil, err
	}
	card := &models.OverviewCard{
		CustomerID:       customerID,
		CardType:         req.CardType,
		CardName:         req.CardName,
		ProviderName:     providerName,
		GroupByDimension: groupBy,
	}

	if err := s.overviewCardRepository.Create(ctx, card, req.Index); err != nil {
		return nil, createError(err, errCardPositionTaken, "failed to create overview card")
	}

	return &dtos.CreateOverviewCardResponse{OverviewCard: *card}, nil
}

func (s *dashboardService) GetTimeseriesGraphs(ctx context.Context, customerID int64) (*dtos.GetTimeseriesGraphsResponse, error) {
	graphs, err := s.timeseriesGraphRepository.GetAll(ctx, customerID)
	if err != nil {
		return nil, fmt.Errorf("failed to get timeseries graphs: %w", err)
	}

	var response dtos.GetTimeseriesGraphsResponse
	response.TimeseriesGraphs = make([]models.TimeseriesGraph, len(graphs))
	for i, graph := range graphs {
		response.TimeseriesGraphs[i] = *graph
	}
	return &response, nil
}

func (s *dashboardService) CreateTimeseriesGraph(ctx context.Context, customerID int64, req *dtos.CreateTimeseriesGraphRequest) (*dtos.CreateTimeseriesGraphResponse, error) {
	graph := &models.TimeseriesGraph{
		CustomerID:       customerID,
		GraphName:        req.GraphName,
		GroupByDimension: req.GroupByDimension,
	}

	if err := s.timeseriesGraphRepository.Create(ctx, graph, req.Index); err != nil {
		return nil, createError(err, errGraphPositionTaken, "failed to create timeseries graph")
	}

	return &dtos.CreateTimeseriesGraphResponse{TimeseriesGraph: *graph}, nil
}

func (s *dashboardService) GetTopCostByDimensionGraphs(ctx context.Context, customerID int64) (*dtos.GetTopCostByDimensionGraphsResponse, error) {
	graphs, err := s.topCostByDimensionGraphRepository.GetAll(ctx, customerID)
	if err != nil {
		return nil, fmt.Errorf("failed to get top cost by dimension graphs: %w", err)
	}

	var response dtos.GetTopCostByDimensionGraphsResponse
	response.TopCostByDimensionGraphs = make([]models.TopCostByDimensionGraph, len(graphs))
	for i, graph := range graphs {
		response.TopCostByDimensionGraphs[i] = *graph
	}
	return &response, nil
}

func (s *dashboardService) CreateTopCostByDimensionGraph(ctx context.Context, customerID int64, req *dtos.CreateTopCostByDimensionGraphRequest) (*dtos.CreateTopCostByDimensionGraphResponse, error) {
	graph := &models.TopCostByDimensionGraph{
		CustomerID:       customerID,
		GraphName:        req.GraphName,
		GroupByDimension: req.GroupByDimension,
	}

	if err := s.topCostByDimensionGraphRepository.Create(ctx, graph, req.Index); err != nil {
		return nil, createError(err, errGraphPositionTaken, "failed to create top cost by dimension graph")
	}

	return &dtos.CreateTopCostByDimensionGraphResponse{TopCostByDimensionGraph: *graph}, nil
}

func (s *dashboardService) DeleteOverviewCard(ctx context.Context, customerID int64, id int64) error {
	return deleteError(s.overviewCardRepository.Delete(ctx, id, customerID), errOverviewCardNotFound)
}

func (s *dashboardService) DeleteTimeseriesGraph(ctx context.Context, customerID int64, id int64) error {
	return deleteError(s.timeseriesGraphRepository.Delete(ctx, id, customerID), errTimeseriesGraphNotFound)
}

func (s *dashboardService) DeleteTopCostByDimensionGraph(ctx context.Context, customerID int64, id int64) error {
	return deleteError(s.topCostByDimensionGraphRepository.Delete(ctx, id, customerID), errTopCostGraphNotFound)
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
