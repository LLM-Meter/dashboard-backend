package service

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

func testWidgets() *WidgetStrategyRegistry {
	return NewWidgetStrategyRegistry(
		NewProviderCardStrategy(nil),
		NewDimensionCardStrategy(nil),
		NewTotalCostTimeseriesStrategy(nil),
		NewDimensionTimeseriesStrategy(nil, nil),
		NewTopCostByDimensionStrategy(nil, nil),
	)
}

func TestWidgetStrategyRegistryRejectsDuplicates(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for duplicate widget strategy")
		}
	}()
	NewWidgetStrategyRegistry(NewProviderCardStrategy(nil), NewProviderCardStrategy(nil))
}

func TestValidateNewWidget(t *testing.T) {
	r := testWidgets()
	tests := []struct {
		name         string
		kind         WidgetKind
		typ          WidgetType
		settings     models.WidgetSettings
		wantErrs     []apperr.FieldError
		wantSettings models.WidgetSettings
	}{
		{
			name:         "provider card is trimmed and lowercased",
			kind:         WidgetKindOverviewCard,
			typ:          WidgetTypeProviderCard,
			settings:     models.WidgetSettings{Provider: "  OpenAI ", Dimension: "  "},
			wantSettings: models.WidgetSettings{Provider: "openai"},
		},
		{
			name:         "dimension timeseries",
			kind:         WidgetKindTimeseriesGraph,
			typ:          WidgetTypeDimensionTimeseries,
			settings:     models.WidgetSettings{Dimension: " Feature "},
			wantSettings: models.WidgetSettings{Dimension: "Feature"},
		},
		{
			name:     "provider card missing provider with dimension",
			kind:     WidgetKindOverviewCard,
			typ:      WidgetTypeProviderCard,
			settings: models.WidgetSettings{Dimension: "feature"},
			wantErrs: []apperr.FieldError{
				{Field: "settings.provider", Message: "settings.provider is required for provider widgets"},
				{Field: "settings.dimension", Message: "settings.dimension must be empty for provider widgets"},
			},
		},
		{
			name:     "top cost graph missing dimension",
			kind:     WidgetKindTopCostByDimensionGraph,
			typ:      WidgetTypeTopCostByDimension,
			wantErrs: []apperr.FieldError{{Field: "settings.dimension", Message: "settings.dimension is required for top_cost_by_dimension widgets"}},
		},
		{
			name:     "dimension too long",
			kind:     WidgetKindTopCostByDimensionGraph,
			typ:      WidgetTypeTopCostByDimension,
			settings: models.WidgetSettings{Dimension: strings.Repeat("d", 65)},
			wantErrs: []apperr.FieldError{{Field: "settings.dimension", Message: "settings.dimension must be at most 64 characters"}},
		},
		{
			name:     "unknown kind",
			kind:     "pie_chart",
			typ:      WidgetTypeProviderCard,
			wantErrs: []apperr.FieldError{{Field: "Kind", Message: "Kind must be one of: overview_card timeseries_graph top_cost_by_dimension_graph"}},
		},
		{
			name:     "fixed total cost chart cannot be saved",
			kind:     WidgetKindTotalCostChart,
			typ:      WidgetTypeTotalCostTimeseries,
			wantErrs: []apperr.FieldError{{Field: "Kind", Message: "Kind must be one of: overview_card timeseries_graph top_cost_by_dimension_graph"}},
		},
		{
			name:     "type from another kind",
			kind:     WidgetKindOverviewCard,
			typ:      WidgetTypeTopCostByDimension,
			wantErrs: []apperr.FieldError{{Field: "Type", Message: "Type must be one of: provider dimension (for overview_card)"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := r.ValidateNewWidget(tt.kind, tt.typ, tt.settings)
			if tt.wantErrs != nil {
				appErr, ok := apperr.As(err)
				if !ok || !reflect.DeepEqual(appErr.Fields, tt.wantErrs) {
					t.Fatalf("got %v, want fields %v", err, tt.wantErrs)
				}
				return
			}
			if err != nil || got != tt.wantSettings {
				t.Fatalf("got (%+v, %v), want %+v", got, err, tt.wantSettings)
			}
		})
	}
}

func TestWidgetStrategyRegistryBuild(t *testing.T) {
	r := testWidgets()
	ctx := context.Background()

	if _, err := r.Build(ctx, WidgetKindOverviewCard, "pie", WidgetQuery{}); err == nil {
		t.Fatal("expected error for unknown widget")
	}

	_, err := r.Build(ctx, WidgetKindTopCostByDimensionGraph, WidgetTypeTopCostByDimension, WidgetQuery{})
	appErr, ok := apperr.As(err)
	want := []apperr.FieldError{{Field: "settings.dimension", Message: "settings.dimension is required for top_cost_by_dimension widgets"}}
	if !ok || !reflect.DeepEqual(appErr.Fields, want) {
		t.Fatalf("missing setting: got %v, want %v", err, want)
	}

	if _, err := buildWidget[*dtos.TotalCostTimeseriesResponse](ctx, NewWidgetStrategyRegistry(stubWidgetStrategy{}), stubWidgetStrategy{}.Kind(), stubWidgetStrategy{}.Type(), WidgetQuery{}); err == nil {
		t.Fatal("expected error when a strategy builds the wrong response type")
	}
}

func TestGetWidgetData(t *testing.T) {
	repo := &fakeWidgetRepository{widget: &models.DashboardWidget{
		ID: 7, CustomerID: 1, Kind: WidgetKindTimeseriesGraph, Type: WidgetTypeTotalCostTimeseries,
		Settings: models.WidgetSettings{Dimension: "feature"},
	}}
	s := &dashboardService{widgets: NewWidgetStrategyRegistry(stubWidgetStrategy{}), dashboardWidgetRepository: repo}

	got, err := s.GetWidgetData(context.Background(), 1, 7, "2026-11-01", "2026-11-22")
	if err != nil {
		t.Fatal(err)
	}
	resp, ok := got.(*dtos.TotalAICostByDimensionResponse)
	want := []dtos.TotalCostByDimensionRow{{DimensionValue: "1 2026-11-01..2026-11-22 feature"}}
	if !ok || !reflect.DeepEqual(resp.TotalCost, want) {
		t.Fatalf("got %#v, want rows %v", got, want)
	}

	if _, err := s.GetWidgetData(context.Background(), 1, 8, "2026-11-01", "2026-11-22"); !errors.Is(err, errWidgetNotFound) {
		t.Fatalf("missing widget: err = %v, want errWidgetNotFound", err)
	}
}

// stubWidgetStrategy echoes its query, and claims a type whose real response differs.
type stubWidgetStrategy struct{}

func (stubWidgetStrategy) Kind() WidgetKind                  { return WidgetKindTimeseriesGraph }
func (stubWidgetStrategy) Type() WidgetType                  { return WidgetTypeTotalCostTimeseries }
func (stubWidgetStrategy) RequiredSettings() []WidgetSetting { return nil }
func (stubWidgetStrategy) Build(_ context.Context, q WidgetQuery) (dtos.WidgetResponse, error) {
	label := strings.Join([]string{strconv.FormatInt(q.CustomerID, 10), q.StartDate + ".." + q.EndDate, q.Settings.Dimension}, " ")
	return &dtos.TotalAICostByDimensionResponse{TotalCost: []dtos.TotalCostByDimensionRow{{DimensionValue: label}}}, nil
}

type fakeWidgetRepository struct {
	repository.DashboardWidgetRepository
	widget *models.DashboardWidget
}

func (f *fakeWidgetRepository) Get(_ context.Context, id, customerID int64) (*models.DashboardWidget, error) {
	if f.widget.ID != id || f.widget.CustomerID != customerID {
		return nil, repository.ErrNotFound
	}
	return f.widget, nil
}
