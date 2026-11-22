package models

import "time"

// WidgetKind is the dashboard section a widget lives in.
type WidgetKind string

// WidgetType picks how a widget's data is built within its kind.
type WidgetType string

// WidgetSettings are a widget's inputs; which ones a type uses depends on the type.
type WidgetSettings struct {
	Provider  string `json:"provider,omitempty"`
	Dimension string `json:"dimension,omitempty"`
}

type DashboardWidget struct {
	ID         int64          `json:"id"`
	CustomerID int64          `json:"customer_id"`
	Kind       WidgetKind     `json:"kind"`
	Type       WidgetType     `json:"type"`
	Name       string         `json:"name"`
	Settings   WidgetSettings `json:"settings"`
	Index      int            `json:"index"`
	CreatedAt  time.Time      `json:"created_at"`
	UpdatedAt  time.Time      `json:"updated_at"`
}
