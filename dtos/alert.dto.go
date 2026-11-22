package dtos

import "github.com/LLM-Meter/dashboard-backend/models"

type AlertRuleRequest struct {
	Name     string                   `json:"name" validate:"required,max=255"`
	Type     string                   `json:"type" validate:"required"`
	Severity string                   `json:"severity" validate:"required,oneof=warning critical"`
	Period   string                   `json:"period"`
	Enabled  *bool                    `json:"enabled"` // nil = true
	Settings models.AlertRuleSettings `json:"settings"`
}

type GetAlertRulesResponse struct {
	Rules []*models.AlertRule `json:"rules"`
}

type AlertRuleResponse struct {
	Rule *models.AlertRule `json:"rule"`
}

type GetAlertsResponse struct {
	Alerts []*models.Alert `json:"alerts"`
	// NextCursor is the id of the last alert when the page is full, else null.
	NextCursor *int64 `json:"next_cursor"`
}

type AlertResponse struct {
	Alert *models.Alert `json:"alert"`
}

type AlertSummaryResponse struct {
	OpenCount          int `json:"open_count"`
	OpenCriticalCount  int `json:"open_critical_count"`
	EnabledRuleCount   int `json:"enabled_rule_count"`
	RuleCount          int `json:"rule_count"`
	TriggeredThisMonth int `json:"triggered_this_month"`
}
