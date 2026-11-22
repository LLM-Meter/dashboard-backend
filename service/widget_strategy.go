package service

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/models"
)

type (
	WidgetKind = models.WidgetKind
	WidgetType = models.WidgetType
)

const (
	WidgetKindOverviewCard            WidgetKind = "overview_card"
	WidgetKindTimeseriesGraph         WidgetKind = "timeseries_graph"
	WidgetKindTopCostByDimensionGraph WidgetKind = "top_cost_by_dimension_graph"
	// WidgetKindTotalCostChart is the dashboard's fixed total cost chart; it is never saved.
	WidgetKindTotalCostChart WidgetKind = "total_cost_chart"
)

// savedWidgetKinds are the kinds customers can save, in the order errors list them.
// They must match the kind CHECK on llm_meter.dashboard_widgets.
var savedWidgetKinds = []WidgetKind{WidgetKindOverviewCard, WidgetKindTimeseriesGraph, WidgetKindTopCostByDimensionGraph}

const (
	WidgetTypeProviderCard        WidgetType = "provider"
	WidgetTypeDimensionCard       WidgetType = "dimension"
	WidgetTypeTotalCostTimeseries WidgetType = "total_cost"
	WidgetTypeDimensionTimeseries WidgetType = "by_dimension"
	WidgetTypeTopCostByDimension  WidgetType = "top_cost_by_dimension"
)

// WidgetSetting is one input of a widget, stored in models.WidgetSettings.
type WidgetSetting int

const (
	WidgetSettingProvider WidgetSetting = iota
	WidgetSettingDimension
)

// allWidgetSettings lists every setting, in the order validation errors are reported.
var allWidgetSettings = []WidgetSetting{WidgetSettingProvider, WidgetSettingDimension}

// widgetSettingFields names each setting as the create-widget request does.
var widgetSettingFields = map[WidgetSetting]string{
	WidgetSettingProvider:  "settings.provider",
	WidgetSettingDimension: "settings.dimension",
}

const maxWidgetSettingLength = 64

func settingValue(s models.WidgetSettings, setting WidgetSetting) string {
	switch setting {
	case WidgetSettingProvider:
		return s.Provider
	case WidgetSettingDimension:
		return s.Dimension
	}
	return ""
}

// WidgetQuery is what a WidgetStrategy needs to build one widget.
type WidgetQuery struct {
	CustomerID int64
	StartDate  string
	EndDate    string
	Settings   models.WidgetSettings
}

// WidgetStrategy builds one widget type. Adding a widget means writing one
// WidgetStrategy and registering it in main.go.
type WidgetStrategy interface {
	Kind() WidgetKind
	Type() WidgetType
	// RequiredSettings lists the settings the widget needs; every other setting must be empty.
	RequiredSettings() []WidgetSetting
	// Build computes the widget's data for the query's date range.
	Build(ctx context.Context, q WidgetQuery) (dtos.WidgetResponse, error)
}

type widgetKey struct {
	kind WidgetKind
	typ  WidgetType
}

// WidgetStrategyRegistry looks up the WidgetStrategy for a widget kind and type.
type WidgetStrategyRegistry struct {
	strategies map[widgetKey]WidgetStrategy
	types      map[WidgetKind][]string
}

func NewWidgetStrategyRegistry(strategies ...WidgetStrategy) *WidgetStrategyRegistry {
	r := &WidgetStrategyRegistry{
		strategies: make(map[widgetKey]WidgetStrategy, len(strategies)),
		types:      make(map[WidgetKind][]string),
	}
	for _, s := range strategies {
		key := widgetKey{s.Kind(), s.Type()}
		if _, dup := r.strategies[key]; dup {
			panic(fmt.Sprintf("widget strategy %s/%s registered twice", s.Kind(), s.Type()))
		}
		r.strategies[key] = s
		r.types[s.Kind()] = append(r.types[s.Kind()], string(s.Type()))
	}
	return r
}

func (r *WidgetStrategyRegistry) Get(kind WidgetKind, typ WidgetType) (WidgetStrategy, bool) {
	s, ok := r.strategies[widgetKey{kind, typ}]
	return s, ok
}

// ValidateNewWidget checks a widget a customer wants to save and returns its settings
// trimmed (provider also lowercased).
func (r *WidgetStrategyRegistry) ValidateNewWidget(kind WidgetKind, typ WidgetType, settings models.WidgetSettings) (models.WidgetSettings, error) {
	if !slices.Contains(savedWidgetKinds, kind) {
		names := make([]string, len(savedWidgetKinds))
		for i, k := range savedWidgetKinds {
			names[i] = string(k)
		}
		return settings, apperr.Validation([]apperr.FieldError{apperr.Field("Kind", "Kind must be one of: "+strings.Join(names, " "))})
	}
	strategy, ok := r.Get(kind, typ)
	if !ok {
		return settings, apperr.Validation([]apperr.FieldError{apperr.Field("Type",
			fmt.Sprintf("Type must be one of: %s (for %s)", strings.Join(r.types[kind], " "), kind))})
	}

	settings = models.WidgetSettings{
		Provider:  strings.ToLower(strings.TrimSpace(settings.Provider)),
		Dimension: strings.TrimSpace(settings.Dimension),
	}
	errs := ValidateWidgetSettings(strategy, settings, true)
	for _, setting := range allWidgetSettings {
		if field := widgetSettingFields[setting]; len(settingValue(settings, setting)) > maxWidgetSettingLength {
			errs = append(errs, apperr.Field(field, fmt.Sprintf("%s must be at most %d characters", field, maxWidgetSettingLength)))
		}
	}
	if len(errs) > 0 {
		return settings, apperr.Validation(errs)
	}
	return settings, nil
}

// Build runs the strategy for kind and type. Saved widgets were validated when
// created; the settings check here guards against rows or callers that skip it.
func (r *WidgetStrategyRegistry) Build(ctx context.Context, kind WidgetKind, typ WidgetType, q WidgetQuery) (dtos.WidgetResponse, error) {
	strategy, ok := r.Get(kind, typ)
	if !ok {
		return nil, fmt.Errorf("unknown widget %s/%s", kind, typ)
	}
	if errs := ValidateWidgetSettings(strategy, q.Settings, false); len(errs) > 0 {
		return nil, apperr.Validation(errs)
	}
	return strategy.Build(ctx, q)
}

// buildWidget is Build with the response narrowed to the type the caller expects.
func buildWidget[R dtos.WidgetResponse](ctx context.Context, r *WidgetStrategyRegistry, kind WidgetKind, typ WidgetType, q WidgetQuery) (R, error) {
	var zero R
	w, err := r.Build(ctx, kind, typ, q)
	if err != nil {
		return zero, err
	}
	resp, ok := w.(R)
	if !ok {
		return zero, fmt.Errorf("widget %s/%s built %T, want %T", kind, typ, w, zero)
	}
	return resp, nil
}

// ValidateWidgetSettings reports required settings that are missing and, when
// rejectUnused is set, settings that don't apply to the widget type.
func ValidateWidgetSettings(strategy WidgetStrategy, settings models.WidgetSettings, rejectUnused bool) []apperr.FieldError {
	required := make(map[WidgetSetting]bool)
	var errs []apperr.FieldError
	for _, setting := range strategy.RequiredSettings() {
		required[setting] = true
		if field := widgetSettingFields[setting]; settingValue(settings, setting) == "" {
			errs = append(errs, apperr.Field(field, fmt.Sprintf("%s is required for %s widgets", field, strategy.Type())))
		}
	}
	if !rejectUnused {
		return errs
	}
	for _, setting := range allWidgetSettings {
		if field := widgetSettingFields[setting]; !required[setting] && settingValue(settings, setting) != "" {
			errs = append(errs, apperr.Field(field, fmt.Sprintf("%s must be empty for %s widgets", field, strategy.Type())))
		}
	}
	return errs
}
