package service

import (
	"reflect"
	"testing"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/models"
)

func testCardStrategies() *CardStrategyRegistry {
	return NewCardStrategyRegistry(NewProviderCardStrategy(nil), NewDimensionCardStrategy(nil))
}

func TestCardStrategyRegistryValidateType(t *testing.T) {
	r := testCardStrategies()
	if errs := r.ValidateType("CardType", models.OverviewCardTypeDimension); errs != nil {
		t.Fatalf("known type: got %v", errs)
	}
	if errs := r.ValidateType("CardType", ""); errs != nil {
		t.Fatalf("empty type is left to the required tag: got %v", errs)
	}
	want := []apperr.FieldError{{Field: "CardType", Message: "CardType must be one of: provider dimension"}}
	if got := r.ValidateType("CardType", "pie"); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestCardStrategyRegistryRejectsDuplicates(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for duplicate card type")
		}
	}()
	NewCardStrategyRegistry(NewProviderCardStrategy(nil), NewProviderCardStrategy(nil))
}

func TestValidateCostOverviewCards(t *testing.T) {
	got := testCardStrategies().ValidateCostOverviewCards([]dtos.CostOverviewCard{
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
	s := &dashboardService{cardStrategies: testCardStrategies()}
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
			provider, groupBy, err := s.validateOverviewCard(&tt.req)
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
