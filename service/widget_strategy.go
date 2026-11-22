package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/dtos"
)

// WidgetKind is where a widget lives on the dashboard; each kind has its own saved
// config table and positions.
type WidgetKind string

const (
	WidgetKindOverviewCard            WidgetKind = "overview_card"
	WidgetKindTimeseriesGraph         WidgetKind = "timeseries_graph"
	WidgetKindTopCostByDimensionGraph WidgetKind = "top_cost_by_dimension_graph"
)

// WidgetType is one widget within a kind. Overview card types match models.OverviewCardType.
type WidgetType string

const (
	WidgetTypeProviderCard        WidgetType = "provider"
	WidgetTypeDimensionCard       WidgetType = "dimension"
	WidgetTypeTotalCostTimeseries WidgetType = "total_cost"
	WidgetTypeDimensionTimeseries WidgetType = "by_dimension"
	WidgetTypeTopCostByDimension  WidgetType = "top_cost_by_dimension"
)

// WidgetSetting is one user-chosen input of a widget. Each request names it in its
// own field (see WidgetSettingFields).
type WidgetSetting int

const (
	WidgetSettingProvider WidgetSetting = iota
	WidgetSettingDimension
)

// allWidgetSettings lists every setting, in the order validation errors are reported.
var allWidgetSettings = []WidgetSetting{WidgetSettingProvider, WidgetSettingDimension}

// WidgetSpec holds a widget's settings. Empty means not set.
type WidgetSpec struct {
	Provider  string
	Dimension string
}

func (s WidgetSpec) value(setting WidgetSetting) string {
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
	Spec       WidgetSpec
}

// WidgetStrategy builds one widget type. Adding a widget means writing one
// WidgetStrategy and registering it in main.go.
type WidgetStrategy interface {
	Kind() WidgetKind
	Type() WidgetType
	// RequiredSettings lists the settings the widget needs; every other setting is unused.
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

// ValidateType returns an error for an unknown, non-empty type of kind; field is the
// request field holding it. An empty type is left to the `required` struct tag.
func (r *WidgetStrategyRegistry) ValidateType(kind WidgetKind, field string, typ WidgetType) []apperr.FieldError {
	if typ == "" {
		return nil
	}
	if _, ok := r.Get(kind, typ); ok {
		return nil
	}
	return []apperr.FieldError{apperr.Field(field, fmt.Sprintf("%s must be one of: %s", field, strings.Join(r.types[kind], " ")))}
}

// defaultWidgetSettingFields names settings when no request-specific names apply.
var defaultWidgetSettingFields = WidgetSettingFields{
	WidgetSettingProvider:  "provider_name",
	WidgetSettingDimension: "dimension",
}

// Build runs the strategy for kind and type. Handlers validate requests first; the
// settings check here only guards against callers that skip it.
func (r *WidgetStrategyRegistry) Build(ctx context.Context, kind WidgetKind, typ WidgetType, q WidgetQuery) (dtos.WidgetResponse, error) {
	strategy, ok := r.Get(kind, typ)
	if !ok {
		return nil, fmt.Errorf("unknown widget %s/%s", kind, typ)
	}
	if errs := ValidateWidgetSettings(strategy, q.Spec, defaultWidgetSettingFields, "", false); len(errs) > 0 {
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

// WidgetSettingFields maps each setting to its field name in one request.
type WidgetSettingFields map[WidgetSetting]string

// ValidateWidgetSettings reports required settings that are missing and, when
// rejectUnused is set, settings that don't apply to the widget type. fieldPrefix is
// prepended to the reported field (e.g. "cards[2].") but not to the message.
func ValidateWidgetSettings(strategy WidgetStrategy, spec WidgetSpec, fields WidgetSettingFields, fieldPrefix string, rejectUnused bool) []apperr.FieldError {
	required := make(map[WidgetSetting]bool)
	var errs []apperr.FieldError
	for _, setting := range strategy.RequiredSettings() {
		required[setting] = true
		if spec.value(setting) == "" {
			errs = append(errs, apperr.Field(fieldPrefix+fields[setting],
				fmt.Sprintf("%s is required for %s %s", fields[setting], strategy.Type(), widgetNoun(strategy.Kind()))))
		}
	}
	if !rejectUnused {
		return errs
	}
	for _, setting := range allWidgetSettings {
		if !required[setting] && spec.value(setting) != "" {
			errs = append(errs, apperr.Field(fieldPrefix+fields[setting],
				fmt.Sprintf("%s must be empty for %s %s", fields[setting], strategy.Type(), widgetNoun(strategy.Kind()))))
		}
	}
	return errs
}

func widgetNoun(kind WidgetKind) string {
	if kind == WidgetKindOverviewCard {
		return "cards"
	}
	return "graphs"
}
