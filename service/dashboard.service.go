package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
	"github.com/jackc/pgx/v5/pgxpool"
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
	db                                *pgxpool.Pool
	aggregatorRepository              repository.AggregatorRepository
	llmModelRepository                repository.LLMModelRepository
	overviewCardRepository            repository.OverviewCardRepository
	timeseriesGraphRepository         repository.TimeseriesGraphRepository
	topCostByDimensionGraphRepository repository.TopCostByDimensionGraphRepository
	usageEventRepository              repository.UsageEventRepository
}

func NewDashboardService(db *pgxpool.Pool,
	aggregatorRepository repository.AggregatorRepository,
	llmModelRepository repository.LLMModelRepository,
	overviewCardRepository repository.OverviewCardRepository,
	timeseriesGraphRepository repository.TimeseriesGraphRepository,
	topCostByDimensionGraphRepository repository.TopCostByDimensionGraphRepository,
	usageEventRepository repository.UsageEventRepository,
) DashboardService {
	return &dashboardService{
		db:                                db,
		aggregatorRepository:              aggregatorRepository,
		llmModelRepository:                llmModelRepository,
		overviewCardRepository:            overviewCardRepository,
		timeseriesGraphRepository:         timeseriesGraphRepository,
		topCostByDimensionGraphRepository: topCostByDimensionGraphRepository,
		usageEventRepository:              usageEventRepository,
	}
}

func (s *dashboardService) GetCostOverview(ctx context.Context, customerID int64, req *dtos.CostOverviewRequest) (*dtos.CostOverviewResponse, error) {
	n := len(req.Cards)
	cards := make([]dtos.CostOverviewCardResponse, n)
	errsCh := make(chan error, n)
	var wg sync.WaitGroup
	for i, card := range req.Cards {
		i, card := i, card
		wg.Add(1)
		go func() {
			defer wg.Done()
			var result dtos.CostOverviewCardResponse
			switch card.CardType {
			case "provider":
				providerCard, err := s.getCostSummaryProviderCard(ctx, req.StartDate, req.EndDate, customerID, card.ProviderName)
				if err != nil {
					errsCh <- err
					return
				}
				result = providerCard
			case "dimension":
				dimensionCard, err := s.getCostSummaryDimensionCard(ctx, req.StartDate, req.EndDate, customerID, card.DimensionName)
				if err != nil {
					errsCh <- err
					return
				}
				result = dimensionCard
			default:
				errsCh <- fmt.Errorf("invalid card type: %s", card.CardType)
				return
			}
			cards[i] = result
		}()
	}
	wg.Wait()
	close(errsCh)
	var allErrs []error
	for err := range errsCh {
		allErrs = append(allErrs, err)
	}
	if len(allErrs) > 0 {
		return nil, errors.Join(allErrs...)
	}
	return &dtos.CostOverviewResponse{Cards: cards}, nil
}

func (s *dashboardService) getCostSummaryDimensionCard(ctx context.Context, startDate, endDate string, customerID int64, dimension string) (dtos.CostOverviewDimensionCardResponse, error) {
	query :=
		`
		with vars as (
			select 
				$1::DATE as start_date,
				$2::DATE as end_date,
				$3::bigint as customer_id,
				$4::text as dimension_name
		),

		cost_aggregations_current_period as (
			select * from llm_meter.daily_cost_aggregations, vars
			where daily_cost_aggregations.customer_id = vars.customer_id
			and (aggregator_name != 'provider')
			and date between vars.start_date and vars.end_date 
		),

		cost_aggregations_previous_period as (
			select * from llm_meter.daily_cost_aggregations, vars
			where daily_cost_aggregations.customer_id = vars.customer_id
			and (aggregator_name != 'provider')
			and date between 
			(vars.start_date - (end_date - start_date) - interval '1 day') and 
			(start_date - interval '1 day')
		),



		dimension_cost_breakdown_current as (
			select ca.aggregator_value as dimension, SUM(ca.cost) as cost 
			from cost_aggregations_current_period ca, vars
			where ca.aggregator_name = vars.dimension_name
			group by ca.aggregator_value
		),


		dimension_cost_breakdown_previous as (
			select ca.aggregator_value as dimension, SUM(ca.cost) as cost 
			from cost_aggregations_previous_period ca, vars
			where ca.aggregator_name = vars.dimension_name
			group by ca.aggregator_value
		),


		dimension_cost_breakdown_and_delta as (
			select 
				case
					when prev.cost is null or prev.cost = 0 then null
					else (cur.cost - prev.cost) / prev.cost
				end as dimension_cost_delta,
				cur.dimension as dimension,
				cur.cost as cost
			from dimension_cost_breakdown_current cur left join 
			dimension_cost_breakdown_previous prev on cur.dimension = prev.dimension
		)


		select 
			dimension,
			cost::float8,
			dimension_cost_delta::float8
		from dimension_cost_breakdown_and_delta order by cost desc, dimension limit 5;
		
	`

	type SQLRow struct {
		Dimension          string   `json:"dimension"`
		Cost               float64  `json:"cost"`
		DimensionCostDelta *float64 `json:"dimension_cost_delta"` // NULL when no previous period
	}
	rowsResult, err := s.db.Query(ctx, query, startDate, endDate, customerID, dimension)
	if err != nil {
		return dtos.CostOverviewDimensionCardResponse{}, fmt.Errorf("failed to query cost summary dimension card: %w", err)
	}
	defer rowsResult.Close()
	var rows []SQLRow
	for rowsResult.Next() {
		var row SQLRow
		if err := rowsResult.Scan(&row.Dimension, &row.Cost, &row.DimensionCostDelta); err != nil {
			return dtos.CostOverviewDimensionCardResponse{}, fmt.Errorf("failed to scan dimension row: %w", err)
		}
		rows = append(rows, row)
	}
	if err := rowsResult.Err(); err != nil {
		return dtos.CostOverviewDimensionCardResponse{}, fmt.Errorf("error iterating dimension rows: %w", err)
	}

	var card dtos.CostOverviewDimensionCardResponse
	card.DimensionValueCosts = make([]dtos.CostOverviewDimensionRow, len(rows))
	card.Dimension = dimension
	card.CardType = "dimension"
	for index, row := range rows {
		card.DimensionValueCosts[index] = dtos.CostOverviewDimensionRow{
			DimensionValue:      row.Dimension,
			Cost:                row.Cost,
			DeltaFromLastPeriod: row.DimensionCostDelta,
		}
	}
	return card, nil
}

func (s *dashboardService) getCostSummaryProviderCard(ctx context.Context, startDate, endDate string, customerID int64, provider string) (dtos.CostOverviewProviderCardResponse, error) {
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

	rowsResult, err := s.db.Query(ctx, query, startDate, endDate, customerID, provider)
	if err != nil {
		return dtos.CostOverviewProviderCardResponse{}, fmt.Errorf("failed to query cost summary provider card: %w", err)
	}
	defer rowsResult.Close()

	card := dtos.CostOverviewProviderCardResponse{
		CardType:       "provider",
		ProviderID:     provider,
		ModelBreakdown: []dtos.CostOverviewModelCost{},
	}
	first := true
	for rowsResult.Next() {
		var (
			total      float64
			totalDelta *float64
			model      *string
			cost       *float64
			delta      *float64
		)
		if err := rowsResult.Scan(&total, &totalDelta, &model, &cost, &delta); err != nil {
			return dtos.CostOverviewProviderCardResponse{}, fmt.Errorf("failed to scan provider row: %w", err)
		}
		if first {
			card.TotalCost = total
			card.DeltaFromLastPeriod = totalDelta
			first = false
		}
		if model == nil {
			continue
		}
		modelCost := 0.0
		if cost != nil {
			modelCost = *cost
		}
		card.ModelBreakdown = append(card.ModelBreakdown, dtos.CostOverviewModelCost{
			ModelName:           *model,
			TotalCost:           modelCost,
			DeltaFromLastPeriod: delta,
		})
	}
	if err := rowsResult.Err(); err != nil {
		return dtos.CostOverviewProviderCardResponse{}, fmt.Errorf("error iterating provider rows: %w", err)
	}

	card.ModelBreakdown = appendOtherModelCost(card.TotalCost, card.ModelBreakdown)
	return card, nil
}

// minOtherModelCost is the smallest unexplained remainder reported as an "other" model row;
// anything below it is treated as rounding noise.
const minOtherModelCost = 0.005

// appendOtherModelCost appends an "other" row for provider spend not attributed to a known
// model of that provider (unpriced models, or model names missing from llm_model).
func appendOtherModelCost(total float64, breakdown []dtos.CostOverviewModelCost) []dtos.CostOverviewModelCost {
	other := total
	for _, m := range breakdown {
		other -= m.TotalCost
	}
	other = math.Round(other*1e6) / 1e6
	if other < minOtherModelCost {
		return breakdown
	}
	return append(breakdown, dtos.CostOverviewModelCost{
		ModelName:           "other",
		TotalCost:           other,
		DeltaFromLastPeriod: nil,
	})
}

// totalCostAggregatorName is the aggregator summed for total spend: every event carries
// exactly one provider tag, so this row set sums to true total spend.
const totalCostAggregatorName = "provider"

func (s *dashboardService) GetTotalCostTimeseries(
	ctx context.Context, customerID int64,
	req *dtos.TotalCostTimeseriesRequest,
) (*dtos.TotalCostTimeseriesResponse, error) {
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

	rowsResult, err := s.db.Query(ctx, query, req.StartDate, req.EndDate, customerID, totalCostAggregatorName)
	if err != nil {
		return nil, fmt.Errorf("failed to query total cost timeseries: %w", err)
	}
	defer rowsResult.Close()

	response := dtos.TotalCostTimeseriesResponse{CostTimeseries: []dtos.CostTimeseriesPoint{}}
	for rowsResult.Next() {
		var (
			date      time.Time
			totalCost float64
		)
		if err := rowsResult.Scan(&date, &totalCost); err != nil {
			return nil, fmt.Errorf("failed to scan total cost timeseries row: %w", err)
		}
		response.CostTimeseries = append(response.CostTimeseries, dtos.CostTimeseriesPoint{
			Date: date.Format(time.DateOnly),
			Cost: totalCost,
		})
	}
	if err := rowsResult.Err(); err != nil {
		return nil, fmt.Errorf("error iterating total cost timeseries rows: %w", err)
	}
	return &response, nil
}

// dimRow is one (day, dimension value) cost row; Value is nil for days without any data.
type dimRow struct {
	Date  string
	Value *string
	Cost  float64
}

func (s *dashboardService) GetAICostTimeseriesByDimension(
	ctx context.Context, customerID int64,
	req *dtos.AICostTimeseriesByDimensionRequest,
) (*dtos.AICostTimeseriesByDimensionResponse, error) {
	possibleValues, err := s.aggregatorRepository.GetPossibleValues(ctx, customerID, req.Dimension)
	if err != nil {
		return nil, fmt.Errorf("failed to get possible values for dimension %s: %w", req.Dimension, err)
	}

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

	rowsResult, err := s.db.Query(ctx, query, req.StartDate, req.EndDate, customerID, req.Dimension)
	if err != nil {
		return nil, fmt.Errorf("failed to query ai cost timeseries by dimension: %w", err)
	}
	defer rowsResult.Close()

	var rows []dimRow
	for rowsResult.Next() {
		var (
			date time.Time
			row  dimRow
		)
		if err := rowsResult.Scan(&date, &row.Value, &row.Cost); err != nil {
			return nil, fmt.Errorf("failed to scan ai cost timeseries by dimension row: %w", err)
		}
		row.Date = date.Format(time.DateOnly)
		rows = append(rows, row)
	}
	if err := rowsResult.Err(); err != nil {
		return nil, fmt.Errorf("error iterating ai cost timeseries by dimension rows: %w", err)
	}

	response := buildDimensionTimeseries(rows, possibleValues)
	return &response, nil
}

// buildDimensionTimeseries expects rows ordered by date. Every day lists every value in the
// same order: values with data by total cost desc (ties by name), then possibleValues not seen.
func buildDimensionTimeseries(rows []dimRow, possibleValues []string) dtos.AICostTimeseriesByDimensionResponse {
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

	rowsResult, err := s.db.Query(ctx, query, customerID, req.Dimension, req.StartDate, req.EndDate)
	if err != nil {
		return nil, fmt.Errorf("failed to query total ai cost by dimension: %w", err)
	}
	defer rowsResult.Close()

	response := dtos.TotalAICostByDimensionResponse{TotalCost: []dtos.TotalCostByDimensionRow{}}
	seen := make(map[string]bool)
	for rowsResult.Next() {
		var row dtos.TotalCostByDimensionRow
		if err := rowsResult.Scan(&row.DimensionValue, &row.TotalCost); err != nil {
			return nil, fmt.Errorf("failed to scan total ai cost by dimension row: %w", err)
		}
		seen[row.DimensionValue] = true
		response.TotalCost = append(response.TotalCost, row)
	}
	if err := rowsResult.Err(); err != nil {
		return nil, fmt.Errorf("error iterating total ai cost by dimension rows: %w", err)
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

// ValidationErrors is returned when a request is well-formed but its fields are inconsistent.
type ValidationErrors []FieldError

func (e ValidationErrors) Error() string {
	msgs := make([]string, len(e))
	for i, fe := range e {
		msgs[i] = fe.Field + ": " + fe.Message
	}
	return "validation failed: " + strings.Join(msgs, "; ")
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

func validateOverviewCard(req *dtos.CreateOverviewCardRequest) (providerName, groupBy *string, err error) {
	providerName = trimmedOrNil(req.ProviderName, true)
	groupBy = trimmedOrNil(req.GroupByDimension, false)
	var errs ValidationErrors
	switch req.CardType {
	case models.OverviewCardTypeProvider:
		if providerName == nil {
			errs = append(errs, FieldError{Field: "provider_name", Message: "provider_name is required for provider cards"})
		}
		if groupBy != nil {
			errs = append(errs, FieldError{Field: "group_by_dimension", Message: "group_by_dimension must be empty for provider cards"})
		}
	case models.OverviewCardTypeDimension:
		if groupBy == nil {
			errs = append(errs, FieldError{Field: "group_by_dimension", Message: "group_by_dimension is required for dimension cards"})
		}
		if providerName != nil {
			errs = append(errs, FieldError{Field: "provider_name", Message: "provider_name must be empty for dimension cards"})
		}
	}
	if len(errs) > 0 {
		return nil, nil, errs
	}
	return providerName, groupBy, nil
}

func (s *dashboardService) CreateOverviewCard(ctx context.Context, customerID int64, req *dtos.CreateOverviewCardRequest) (*dtos.CreateOverviewCardResponse, error) {
	providerName, groupBy, err := validateOverviewCard(req)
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
		return nil, fmt.Errorf("failed to create overview card: %w", err)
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
		return nil, fmt.Errorf("failed to create timeseries graph: %w", err)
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
		return nil, fmt.Errorf("failed to create top cost by dimension graph: %w", err)
	}

	return &dtos.CreateTopCostByDimensionGraphResponse{TopCostByDimensionGraph: *graph}, nil
}

func (s *dashboardService) DeleteOverviewCard(ctx context.Context, customerID int64, id int64) error {
	return s.overviewCardRepository.Delete(ctx, id, customerID)
}

func (s *dashboardService) DeleteTimeseriesGraph(ctx context.Context, customerID int64, id int64) error {
	return s.timeseriesGraphRepository.Delete(ctx, id, customerID)
}

func (s *dashboardService) DeleteTopCostByDimensionGraph(ctx context.Context, customerID int64, id int64) error {
	return s.topCostByDimensionGraphRepository.Delete(ctx, id, customerID)
}

func (s *dashboardService) GetUnpricedModels(ctx context.Context, customerID int64, start, end string) (*dtos.GetUnpricedModelsResponse, error) {
	unpriced, err := s.usageEventRepository.ListUnpricedModels(ctx, customerID, start, end)
	if err != nil {
		return nil, fmt.Errorf("failed to get unpriced models: %w", err)
	}
	return &dtos.GetUnpricedModelsResponse{UnpricedModels: unpriced}, nil
}
