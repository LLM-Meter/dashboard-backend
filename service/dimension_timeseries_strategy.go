package service

import (
	"context"
	"fmt"
	"sort"

	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

// DimensionTimeseriesStrategy builds daily spend per value of one dimension (a timeseries
// graph grouped by a dimension).
type DimensionTimeseriesStrategy struct {
	costQueries repository.CostQueryRepository
	aggregators repository.AggregatorRepository
}

func NewDimensionTimeseriesStrategy(costQueries repository.CostQueryRepository, aggregators repository.AggregatorRepository) *DimensionTimeseriesStrategy {
	return &DimensionTimeseriesStrategy{costQueries: costQueries, aggregators: aggregators}
}

func (*DimensionTimeseriesStrategy) Kind() WidgetKind { return WidgetKindTimeseriesGraph }

func (*DimensionTimeseriesStrategy) Type() WidgetType { return WidgetTypeDimensionTimeseries }

func (*DimensionTimeseriesStrategy) RequiredSettings() []WidgetSetting {
	return []WidgetSetting{WidgetSettingDimension}
}

func (s *DimensionTimeseriesStrategy) Build(ctx context.Context, q WidgetQuery) (dtos.WidgetResponse, error) {
	possibleValues, err := s.aggregators.GetPossibleValues(ctx, q.CustomerID, q.Settings.Dimension)
	if err != nil {
		return nil, fmt.Errorf("failed to get possible values for dimension %s: %w", q.Settings.Dimension, err)
	}

	rows, err := s.costQueries.DailyByDimension(ctx, q.CustomerID, q.StartDate, q.EndDate, q.Settings.Dimension)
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
