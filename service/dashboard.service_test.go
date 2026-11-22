package service

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

func TestBuildDimensionTimeseries(t *testing.T) {
	rows := []repository.DailyDimensionCost{
		{Date: "2026-11-01", Value: strPtr("chat"), Cost: 1},
		{Date: "2026-11-01", Value: strPtr("search"), Cost: 5},
		{Date: "2026-11-02", Value: nil},
		{Date: "2026-11-03", Value: strPtr("agent"), Cost: 1},
		{Date: "2026-11-03", Value: strPtr("chat"), Cost: 2},
	}
	got := buildDimensionTimeseries(rows, []string{"summarize", "chat", "zeta"})

	wantDays := []string{"2026-11-01", "2026-11-02", "2026-11-03"}
	// search (5) > chat (3) > agent (1); then unseen possible values in stored order.
	wantOrder := []string{"search", "chat", "agent", "summarize", "zeta"}
	wantCosts := map[string][]float64{
		"2026-11-01": {5, 1, 0, 0, 0},
		"2026-11-02": {0, 0, 0, 0, 0},
		"2026-11-03": {0, 2, 1, 0, 0},
	}

	if len(got.CostTimeseries) != len(wantDays) {
		t.Fatalf("got %d days, want %d", len(got.CostTimeseries), len(wantDays))
	}
	for i, day := range got.CostTimeseries {
		if day.Date != wantDays[i] {
			t.Errorf("day %d = %s, want %s", i, day.Date, wantDays[i])
		}
		var order []string
		var costs []float64
		for _, v := range day.DimensionValues {
			order = append(order, v.DimensionValue)
			costs = append(costs, v.Cost)
		}
		if !reflect.DeepEqual(order, wantOrder) {
			t.Errorf("%s order = %v, want %v", day.Date, order, wantOrder)
		}
		if !reflect.DeepEqual(costs, wantCosts[day.Date]) {
			t.Errorf("%s costs = %v, want %v", day.Date, costs, wantCosts[day.Date])
		}
	}
}

func TestBuildDimensionTimeseriesTiesByName(t *testing.T) {
	rows := []repository.DailyDimensionCost{
		{Date: "2026-11-01", Value: strPtr("b"), Cost: 2},
		{Date: "2026-11-01", Value: strPtr("a"), Cost: 2},
	}
	got := buildDimensionTimeseries(rows, nil)
	if v := got.CostTimeseries[0].DimensionValues; v[0].DimensionValue != "a" || v[1].DimensionValue != "b" {
		t.Errorf("tie order = %+v, want a then b", v)
	}
}

func TestBuildDimensionTimeseriesEmpty(t *testing.T) {
	got := buildDimensionTimeseries([]repository.DailyDimensionCost{{Date: "2026-11-01"}}, []string{"x"})
	if len(got.CostTimeseries) != 1 || len(got.CostTimeseries[0].DimensionValues) != 1 ||
		got.CostTimeseries[0].DimensionValues[0] != (dtos.DimensionValueCost{DimensionValue: "x"}) {
		t.Errorf("got %+v", got)
	}
}

type fakeValueAggregators struct {
	fakeAlertAggregators
	values    []string
	gotName   string
	gotLimit  int
	valueCall int
}

func (f *fakeValueAggregators) DimensionValues(_ context.Context, _ int64, name string, limit int) ([]string, error) {
	f.valueCall++
	f.gotName, f.gotLimit = name, limit
	return f.values, nil
}

func TestGetAggregatorValues(t *testing.T) {
	ctx := context.Background()
	repo := &fakeValueAggregators{fakeAlertAggregators: fakeAlertAggregators{names: []string{"provider", "feature"}}, values: []string{"chat", "search"}}
	svc := NewDashboardService(nil, nil, repo, nil, nil)

	_, err := svc.GetAggregatorValues(ctx, 1, "nope")
	if !errors.Is(err, apperr.NotFound("Dimension not found")) {
		t.Fatalf("unknown name: err = %v, want not found Dimension not found", err)
	}
	if repo.valueCall != 0 {
		t.Fatal("DimensionValues called for an unknown name")
	}

	got, err := svc.GetAggregatorValues(ctx, 1, "feature")
	if err != nil || !reflect.DeepEqual(got.Values, []string{"chat", "search"}) {
		t.Fatalf("feature: %+v, %v", got, err)
	}
	if repo.gotName != "feature" || repo.gotLimit != 500 {
		t.Fatalf("DimensionValues(%q, %d), want (feature, 500)", repo.gotName, repo.gotLimit)
	}
}

func TestAppendOtherModelCost(t *testing.T) {
	base := []dtos.CostOverviewModelCost{{ModelName: "gpt-4o", TotalCost: 10}, {ModelName: "gpt-4o-mini", TotalCost: 2}}

	got := appendOtherModelCost(12.005, base)
	if len(got) != 3 || got[2].ModelName != "other" || got[2].TotalCost != 0.005 || got[2].DeltaFromLastPeriod != nil {
		t.Errorf("remainder 0.005: got %+v, want other row of 0.005", got)
	}

	got = appendOtherModelCost(12.004, base)
	if len(got) != 2 {
		t.Errorf("remainder 0.004: got %+v, want no other row", got)
	}

	got = appendOtherModelCost(3.5, nil)
	if len(got) != 1 || got[0].TotalCost != 3.5 {
		t.Errorf("no models: got %+v, want single other row", got)
	}

	if got = appendOtherModelCost(0, nil); len(got) != 0 {
		t.Errorf("zero total: got %+v", got)
	}
}
