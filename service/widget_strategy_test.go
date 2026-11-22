package service

import (
	"context"
	"reflect"
	"testing"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/models"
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

func TestWidgetStrategyRegistryValidateType(t *testing.T) {
	r := testWidgets()
	if errs := r.ValidateType(WidgetKindOverviewCard, "CardType", WidgetType(models.OverviewCardTypeDimension)); errs != nil {
		t.Fatalf("known type: got %v", errs)
	}
	if errs := r.ValidateType(WidgetKindOverviewCard, "CardType", ""); errs != nil {
		t.Fatalf("empty type is left to the required tag: got %v", errs)
	}
	want := []apperr.FieldError{{Field: "CardType", Message: "CardType must be one of: provider dimension"}}
	if got := r.ValidateType(WidgetKindOverviewCard, "CardType", "pie"); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := r.ValidateType(WidgetKindOverviewCard, "CardType", WidgetTypeTopCostByDimension); !reflect.DeepEqual(got, want) {
		t.Fatalf("graph types must not be valid card types: got %v", got)
	}
	want = []apperr.FieldError{{Field: "type", Message: "type must be one of: total_cost by_dimension"}}
	if got := r.ValidateType(WidgetKindTimeseriesGraph, "type", "provider"); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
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
	want := []apperr.FieldError{{Field: "dimension", Message: "dimension is required for top_cost_by_dimension graphs"}}
	if !ok || !reflect.DeepEqual(appErr.Fields, want) {
		t.Fatalf("missing setting: got %v, want %v", err, want)
	}

	if _, err := buildWidget[*dtos.TotalCostTimeseriesResponse](ctx, NewWidgetStrategyRegistry(stubWidgetStrategy{}), WidgetKindTimeseriesGraph, WidgetTypeTotalCostTimeseries, WidgetQuery{}); err == nil {
		t.Fatal("expected error when a strategy builds the wrong response type")
	}
}

type stubWidgetStrategy struct{}

func (stubWidgetStrategy) Kind() WidgetKind                  { return WidgetKindTimeseriesGraph }
func (stubWidgetStrategy) Type() WidgetType                  { return WidgetTypeTotalCostTimeseries }
func (stubWidgetStrategy) RequiredSettings() []WidgetSetting { return nil }
func (stubWidgetStrategy) Build(context.Context, WidgetQuery) (dtos.WidgetResponse, error) {
	return &dtos.TotalAICostByDimensionResponse{}, nil
}

func TestWidgetStrategyRegistryRejectsDuplicates(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for duplicate card type")
		}
	}()
	NewWidgetStrategyRegistry(NewProviderCardStrategy(nil), NewProviderCardStrategy(nil))
}

func TestValidateCostOverviewCards(t *testing.T) {
	got := testWidgets().ValidateCostOverviewCards([]dtos.CostOverviewCard{
		{CardType: "provider"},
		{CardType: "dimension", ProviderName: "openai"},
		{CardType: "pie"},
		{CardType: "provider", ProviderName: "openai", DimensionName: "feature"},
	})
	want := []apperr.FieldError{
		{Field: "CardType", Message: "CardType must be one of: provider dimension"},
		{Field: "cards[0].provider_name", Message: "provider_name is required for provider cards"},
		{Field: "cards[1].dimension_name", Message: "dimension_name is required for dimension cards"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}

func TestValidateOverviewCard(t *testing.T) {
	r := testWidgets()
	str := func(v string) *string { return &v }

	tests := []struct {
		name         string
		req          dtos.CreateOverviewCardRequest
		wantErrs     []apperr.FieldError
		wantProvider *string
		wantGroupBy  *string
	}{
		{
			name:         "provider is trimmed and lowercased",
			req:          dtos.CreateOverviewCardRequest{CardType: "provider", ProviderName: str("  OpenAI "), GroupByDimension: str("  ")},
			wantProvider: str("openai"),
		},
		{
			name:        "dimension",
			req:         dtos.CreateOverviewCardRequest{CardType: "dimension", GroupByDimension: str(" Feature ")},
			wantGroupBy: str("Feature"),
		},
		{
			name: "provider missing name with group by",
			req:  dtos.CreateOverviewCardRequest{CardType: "provider", GroupByDimension: str("feature")},
			wantErrs: []apperr.FieldError{
				{Field: "provider_name", Message: "provider_name is required for provider cards"},
				{Field: "group_by_dimension", Message: "group_by_dimension must be empty for provider cards"},
			},
		},
		{
			name: "dimension missing group by with provider",
			req:  dtos.CreateOverviewCardRequest{CardType: "dimension", ProviderName: str("openai")},
			wantErrs: []apperr.FieldError{
				{Field: "group_by_dimension", Message: "group_by_dimension is required for dimension cards"},
				{Field: "provider_name", Message: "provider_name must be empty for dimension cards"},
			},
		},
		{
			name:     "unknown type",
			req:      dtos.CreateOverviewCardRequest{CardType: "pie"},
			wantErrs: []apperr.FieldError{{Field: "CardType", Message: "CardType must be one of: provider dimension"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider, groupBy, err := r.validateOverviewCard(&tt.req)
			if tt.wantErrs != nil {
				appErr, ok := apperr.As(err)
				if !ok || !reflect.DeepEqual(appErr.Fields, tt.wantErrs) {
					t.Fatalf("got %v, want fields %v", err, tt.wantErrs)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(provider, tt.wantProvider) || !reflect.DeepEqual(groupBy, tt.wantGroupBy) {
				t.Fatalf("got (%v, %v), want (%v, %v)", deref(provider), deref(groupBy), deref(tt.wantProvider), deref(tt.wantGroupBy))
			}
		})
	}
}
