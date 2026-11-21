package service

import (
	"context"
	"errors"
	"fmt"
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
			cost,
			dimension_cost_delta
		from dimension_cost_breakdown_and_delta order by cost desc limit 5;
		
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
		delta := 0.0
		if row.DimensionCostDelta != nil {
			delta = *row.DimensionCostDelta
		}
		card.DimensionValueCosts[index] = dtos.CostOverviewDimensionRow{
			DimensionValue:      row.Dimension,
			Cost:                row.Cost,
			DeltaFromLastPeriod: delta,
		}
	}
	return card, nil
}

func (s *dashboardService) getCostSummaryProviderCard(ctx context.Context, startDate, endDate string, customerID int64, provider string) (dtos.CostOverviewProviderCardResponse, error) {

	query :=
		`
		with vars as (
			select 
				$1::DATE as start_date,
				$2::DATE as end_date,
				$3::bigint as customer_id,
				$4::text as provider
		),

		cost_aggregations_current_period as (
			select * from llm_meter.daily_cost_aggregations, vars
			where daily_cost_aggregations.customer_id = vars.customer_id
			and (aggregator_name = 'provider' or aggregator_name = 'model')
			and date between vars.start_date and vars.end_date 
		),

		cost_aggregations_previous_period as (
			select * from llm_meter.daily_cost_aggregations, vars
			where daily_cost_aggregations.customer_id = vars.customer_id
			and (aggregator_name = 'provider' or aggregator_name = 'model')
			and date between 
			(vars.start_date - (end_date - start_date) - interval '1 day') and 
			(start_date - interval '1 day')
		),

		total_provider_cost_current as (
			select SUM(cost) as total from cost_aggregations_current_period, vars
			where aggregator_name = 'provider'
			and aggregator_value = vars.provider
		),

		total_provider_cost_previous as (
			select SUM(cost) as total from cost_aggregations_previous_period, vars
			where aggregator_name = 'provider'
			and aggregator_value = vars.provider
		),


		total_provider_cost_delta as (
			select 
				case
					when prev.total is null or prev.total = 0 then null
					else (cur.total - prev.total) / prev.total
				end as delta
			from total_provider_cost_current cur, total_provider_cost_previous prev
		),


		model_cost_breakdown_current as (
			select ca.aggregator_value as model, SUM(ca.cost) as cost
			from cost_aggregations_current_period ca, vars
			where ca.aggregator_name = 'model'
			  and ca.aggregator_value in (
			      select distinct lm.model from llm_meter.llm_model lm where lm.provider = vars.provider
			  )
			group by ca.aggregator_value
		),


		model_cost_breakdown_previous as (
			select ca.aggregator_value as model, SUM(ca.cost) as cost
			from cost_aggregations_previous_period ca, vars
			where ca.aggregator_name = 'model'
			  and ca.aggregator_value in (
			      select distinct lm.model from llm_meter.llm_model lm where lm.provider = vars.provider
			  )
			group by ca.aggregator_value
		),


		model_cost_breakdown_and_delta as (
			select 
				case
					when prev.cost is null or prev.cost = 0 then null
					else (cur.cost - prev.cost) / prev.cost
				end as model_cost_delta,
				cur.model as model,
				cur.cost as cost
			from model_cost_breakdown_current cur left join 
			model_cost_breakdown_previous prev on cur.model = prev.model
		)

		select 
			total_provider_cost_current.total as total_provider_cost,
			total_provider_cost_delta.delta as total_provider_cost_delta,
			model_cost_breakdown_and_delta.*

		from model_cost_breakdown_and_delta, total_provider_cost_current, total_provider_cost_delta;
	`

	type SQLRow struct {
		TotalProviderCost      float64  `json:"total_provider_cost"`
		TotalProviderCostDelta *float64 `json:"total_provider_cost_delta"` // NULL when no previous period
		ModelCostDelta         *float64 `json:"model_cost_delta"`          // NULL when no previous period
		Model                  string   `json:"model"`
		Cost                   float64  `json:"cost"`
	}

	rowsResult, err := s.db.Query(ctx, query, startDate, endDate, customerID, provider)
	if err != nil {
		return dtos.CostOverviewProviderCardResponse{}, fmt.Errorf("failed to query cost summary provider card: %w", err)
	}
	defer rowsResult.Close()
	var rows []SQLRow
	for rowsResult.Next() {
		var row SQLRow
		if err := rowsResult.Scan(&row.TotalProviderCost, &row.TotalProviderCostDelta, &row.ModelCostDelta, &row.Model, &row.Cost); err != nil {
			return dtos.CostOverviewProviderCardResponse{}, fmt.Errorf("failed to scan provider row: %w", err)
		}
		rows = append(rows, row)
	}
	if err := rowsResult.Err(); err != nil {
		return dtos.CostOverviewProviderCardResponse{}, fmt.Errorf("error iterating provider rows: %w", err)
	}

	var card dtos.CostOverviewProviderCardResponse
	card.ProviderID = provider
	card.CardType = "provider"
	card.ModelBreakdown = make([]dtos.CostOverviewModelCost, 0, len(rows))
	for _, row := range rows {
		if card.TotalCost == 0 {
			card.TotalCost = row.TotalProviderCost
			totalDelta := 0.0
			if row.TotalProviderCostDelta != nil {
				totalDelta = *row.TotalProviderCostDelta
			}
			card.DeltaFromLastPeriod = totalDelta
		}
		modelDelta := 0.0
		if row.ModelCostDelta != nil {
			modelDelta = *row.ModelCostDelta
		}
		card.ModelBreakdown = append(card.ModelBreakdown, dtos.CostOverviewModelCost{
			ModelName:           row.Model,
			TotalCost:           row.Cost,
			DeltaFromLastPeriod: modelDelta,
		})
	}
	return card, nil
}

func (s *dashboardService) GetTotalCostTimeseries(
	ctx context.Context, customerID int64,
	req *dtos.TotalCostTimeseriesRequest,
) (*dtos.TotalCostTimeseriesResponse, error) {
	query :=
		`
		SELECT
    		COALESCE(SUM(ca.cost), 0) AS total_cost,
    		d.day_series::date AS date
		FROM
    	generate_series(
    	    $1::date,
    	    $2::date,
    	    '1 day'::interval
    	) AS d(day_series)
		LEFT JOIN
    		llm_meter.daily_cost_aggregations ca
    		ON ca.date::date = d.day_series::date and customer_id = $3::bigint
		GROUP BY
    	d.day_series::date
		ORDER BY
    	d.day_series::date;
	`

	type SQLRow struct {
		Date      time.Time `json:"date"`
		TotalCost float64   `json:"total_cost"`
	}

	rowsResult, err := s.db.Query(ctx, query, req.StartDate, req.EndDate, customerID)
	if err != nil {
		return nil, fmt.Errorf("failed to query total cost timeseries: %w", err)
	}

	var rows []SQLRow
	for rowsResult.Next() {
		var row SQLRow
		if err := rowsResult.Scan(&row.TotalCost, &row.Date); err != nil {
			return nil, fmt.Errorf("failed to scan total cost timeseries row: %w", err)
		}
		rows = append(rows, row)
	}
	if err := rowsResult.Err(); err != nil {
		return nil, fmt.Errorf("error iterating total cost timeseries rows: %w", err)
	}

	var response dtos.TotalCostTimeseriesResponse
	response.CostTimeseries = make([]dtos.CostTimeseriesPoint, len(rows))
	for index, row := range rows {
		response.CostTimeseries[index] = dtos.CostTimeseriesPoint{
			Date: row.Date.Format("2006-01-02"),
			Cost: row.TotalCost,
		}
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
	possibleValuesMap := make(map[string]bool)
	for _, value := range possibleValues {
		if _, ok := possibleValuesMap[value]; !ok {
			possibleValuesMap[value] = true
		}
	}

	query :=
		`
		select
			ca.aggregator_value as dimension_value,
		    COALESCE(SUM(ca.cost), 0) AS total_cost,
		    d.day_series::date AS date
		FROM
		    generate_series(
		        $1::date,
		        $2::date,
		        '1 day'::interval
		    ) AS d(day_series)
		LEFT JOIN
		    llm_meter.daily_cost_aggregations ca
		    ON ca.date::date = d.day_series::date and customer_id = $3::bigint and ca.aggregator_name = $4::text
		GROUP BY
		    d.day_series::date, ca.aggregator_value
		ORDER BY
		    d.day_series::date;
	`

	type SQLRow struct {
		DimensionValue *string   `json:"dimension_value"`
		TotalCost      float64   `json:"total_cost"`
		Date           time.Time `json:"date"`
	}

	rowsResult, err := s.db.Query(ctx, query, req.StartDate, req.EndDate, customerID, req.Dimension)
	if err != nil {
		return nil, fmt.Errorf("failed to query ai cost timeseries by dimension: %w", err)
	}
	defer rowsResult.Close()
	var rows []SQLRow
	for rowsResult.Next() {
		var row SQLRow
		if err := rowsResult.Scan(&row.DimensionValue, &row.TotalCost, &row.Date); err != nil {
			return nil, fmt.Errorf("failed to scan ai cost timeseries by dimension row: %w", err)
		}
		rows = append(rows, row)
		if row.DimensionValue != nil {
			if _, ok := possibleValuesMap[*row.DimensionValue]; !ok {
				possibleValues = append(possibleValues, *row.DimensionValue)
				possibleValuesMap[*row.DimensionValue] = true
			}
		}
	}
	if err := rowsResult.Err(); err != nil {
		return nil, fmt.Errorf("error iterating ai cost timeseries by dimension rows: %w", err)
	}

	// group rows by date
	groupedRows := make(map[string][]SQLRow)
	for _, row := range rows {
		groupedRows[row.Date.Format("2006-01-02")] = append(groupedRows[row.Date.Format("2006-01-02")], row)
	}

	var response dtos.AICostTimeseriesByDimensionResponse
	response.CostTimeseries = make([]dtos.CostTimeseriesByDimensionDay, 0, len(groupedRows))

	for date, rows := range groupedRows {
		var day dtos.CostTimeseriesByDimensionDay
		day.Date = date
		day.DimensionValues = make([]dtos.DimensionValueCost, len(possibleValues))
		for i, value := range possibleValues {

			var cost float64
			for _, row := range rows {
				if row.DimensionValue != nil && *row.DimensionValue == value {
					cost = row.TotalCost
				}
			}

			day.DimensionValues[i] = dtos.DimensionValueCost{
				DimensionValue: value,
				Cost:           cost,
			}
		}
		response.CostTimeseries = append(response.CostTimeseries, day)
	}

	return &response, nil
}

func (s *dashboardService) GetTotalAICostByDimension(ctx context.Context, customerID int64, req *dtos.TotalAICostByDimensionRequest) (*dtos.TotalAICostByDimensionResponse, error) {
	possibleValues, err := s.aggregatorRepository.GetPossibleValues(ctx, customerID, req.Dimension)
	if err != nil {
		return nil, fmt.Errorf("failed to get possible values for dimension %s: %w", req.Dimension, err)
	}
	possibleValuesMap := make(map[string]bool)
	for _, value := range possibleValues {
		if _, ok := possibleValuesMap[value]; !ok {
			possibleValuesMap[value] = true
		}
	}

	query :=
		`
		select
			ca.aggregator_value as dimension_value,
			COALESCE(SUM(ca.cost), 0) AS total_cost
		from llm_meter.daily_cost_aggregations ca
		where 
			ca.customer_id = $1::bigint 
			and ca.aggregator_name = $2::text 
			and ca.date between $3::date and $4::date
		group by ca.aggregator_value;
	`

	type SQLRow struct {
		DimensionValue string  `json:"dimension_value"`
		TotalCost      float64 `json:"total_cost"`
	}

	rowsResult, err := s.db.Query(ctx, query, customerID, req.Dimension, req.StartDate, req.EndDate)
	if err != nil {
		return nil, fmt.Errorf("failed to query total ai cost by dimension: %w", err)
	}
	defer rowsResult.Close()
	var rows []SQLRow
	for rowsResult.Next() {
		var row SQLRow
		if err := rowsResult.Scan(&row.DimensionValue, &row.TotalCost); err != nil {
			return nil, fmt.Errorf("failed to scan total ai cost by dimension row: %w", err)
		}
		rows = append(rows, row)
		if _, ok := possibleValuesMap[row.DimensionValue]; !ok {
			possibleValues = append(possibleValues, row.DimensionValue)
			possibleValuesMap[row.DimensionValue] = true
		}
	}
	if err := rowsResult.Err(); err != nil {
		return nil, fmt.Errorf("error iterating total ai cost by dimension rows: %w", err)
	}

	var response dtos.TotalAICostByDimensionResponse
	response.TotalCost = make([]dtos.TotalCostByDimensionRow, len(possibleValues))
	for i, value := range possibleValues {
		var totalCost float64
		for _, row := range rows {
			if row.DimensionValue == value {
				totalCost = row.TotalCost
				break
			}
		}
		response.TotalCost[i] = dtos.TotalCostByDimensionRow{
			DimensionValue: value,
			TotalCost:      totalCost,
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

func (s *dashboardService) CreateOverviewCard(ctx context.Context, customerID int64, req *dtos.CreateOverviewCardRequest) (*dtos.CreateOverviewCardResponse, error) {
	card := &models.OverviewCard{
		CustomerID:       customerID,
		CardType:         req.CardType,
		CardName:         req.CardName,
		GroupByDimension: req.GroupByDimension,
		Index:            req.Index,
	}

	if err := s.overviewCardRepository.Create(ctx, card); err != nil {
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
		Index:            req.Index,
	}

	if err := s.timeseriesGraphRepository.Create(ctx, graph); err != nil {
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
		Index:            req.Index,
	}

	if err := s.topCostByDimensionGraphRepository.Create(ctx, graph); err != nil {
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
