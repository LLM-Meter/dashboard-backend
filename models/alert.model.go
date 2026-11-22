package models

import "time"

type (
	AlertRuleType       string
	AlertSeverity       string
	AlertPeriod         string
	AlertStatus         string
	AlertResolvedReason string
	AlertBaseline       string
)

const (
	AlertRuleTypeBudgetPercent AlertRuleType = "budget_percent"
	AlertRuleTypeSpendAmount   AlertRuleType = "spend_amount"
	AlertRuleTypeCostSpike     AlertRuleType = "cost_spike"

	AlertSeverityWarning  AlertSeverity = "warning"
	AlertSeverityCritical AlertSeverity = "critical"

	AlertPeriodDay   AlertPeriod = "day"
	AlertPeriodWeek  AlertPeriod = "week"
	AlertPeriodMonth AlertPeriod = "month"

	AlertStatusOpen     AlertStatus = "open"
	AlertStatusResolved AlertStatus = "resolved"

	AlertResolvedManual           AlertResolvedReason = "manual"
	AlertResolvedPeriodEnded      AlertResolvedReason = "period_ended"
	AlertResolvedConditionCleared AlertResolvedReason = "condition_cleared"
	AlertResolvedRuleDisabled     AlertResolvedReason = "rule_disabled"

	AlertBaselineDay   AlertBaseline = "day"
	AlertBaselineWeek  AlertBaseline = "week"
	AlertBaselineMonth AlertBaseline = "month"
)

// AlertRuleSettings are a rule's inputs. Which fields apply depends on the rule type.
type AlertRuleSettings struct {
	BudgetAmount *float64      `json:"budget_amount,omitempty"`
	Percent      *float64      `json:"percent,omitempty"`
	Amount       *float64      `json:"amount,omitempty"`
	MinDailyCost *float64      `json:"min_daily_cost,omitempty"`
	Baseline     AlertBaseline `json:"baseline,omitempty"`
	Dimension    string        `json:"dimension,omitempty"`
	Value        string        `json:"value,omitempty"`
}

type AlertRule struct {
	ID         int64             `json:"id"`
	CustomerID int64             `json:"-"`
	Name       string            `json:"name"`
	Type       AlertRuleType     `json:"type"`
	Severity   AlertSeverity     `json:"severity"`
	Period     AlertPeriod       `json:"period"`
	Settings   AlertRuleSettings `json:"settings"`
	Enabled    bool              `json:"enabled"`
	CreatedAt  time.Time         `json:"created_at"`
	UpdatedAt  time.Time         `json:"updated_at"`
	// Read-only, computed by the repository from alerts.
	HasOpenAlert    bool       `json:"has_open_alert"`
	LastTriggeredAt *time.Time `json:"last_triggered_at"`
}

type Alert struct {
	ID             int64                `json:"id"`
	CustomerID     int64                `json:"-"`
	RuleID         int64                `json:"rule_id"`
	Title          string               `json:"title"`
	Message        string               `json:"message"`
	Severity       AlertSeverity        `json:"severity"`
	Status         AlertStatus          `json:"status"`
	PeriodStart    string               `json:"period_start"` // YYYY-MM-DD
	ObservedValue  float64              `json:"observed_value"`
	ThresholdValue float64              `json:"threshold_value"`
	TriggeredAt    time.Time            `json:"triggered_at"`
	ResolvedAt     *time.Time           `json:"resolved_at"`
	ResolvedReason *AlertResolvedReason `json:"resolved_reason"`
}
