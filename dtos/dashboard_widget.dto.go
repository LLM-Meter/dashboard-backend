package dtos

import "github.com/LLM-Meter/dashboard-backend/models"

type CreateWidgetRequest struct {
	Kind     models.WidgetKind     `json:"kind" validate:"required"`
	Type     models.WidgetType     `json:"type" validate:"required"`
	Name     string                `json:"name" validate:"required,max=255"`
	Settings models.WidgetSettings `json:"settings"`
	Index    *int                  `json:"index" validate:"omitempty,gte=0"`
}

type GetWidgetsResponse struct {
	Widgets []models.DashboardWidget `json:"widgets"`
}

type CreateWidgetResponse struct {
	Widget models.DashboardWidget `json:"widget"`
}
