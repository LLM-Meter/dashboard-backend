package jobs

import (
	"context"
	"time"

	"github.com/LLM-Meter/dashboard-backend/service"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
)

// AlertEvaluationArgs evaluates one customer's enabled alert rules.
type AlertEvaluationArgs struct {
	CustomerID int64 `json:"customer_id"`
}

func (AlertEvaluationArgs) Kind() string { return "alert_evaluation" }

// AlertEvaluationListener queues an alert evaluation for every aggregated customer.
type AlertEvaluationListener struct {
	interval time.Duration
}

// NewAlertEvaluationListener takes the aggregation interval, which bounds how often a
// customer's evaluation is queued.
func NewAlertEvaluationListener(interval time.Duration) *AlertEvaluationListener {
	return &AlertEvaluationListener{interval: interval}
}

func (l *AlertEvaluationListener) OnCustomerAggregated(ctx context.Context, tx pgx.Tx, customerID int64) error {
	// ByArgs alone would never re-run: River's default unique states include completed.
	// River's default ByState is kept: customizing it falls back to a slow deprecated unique path in v0.14.
	_, err := river.ClientFromContext[pgx.Tx](ctx).InsertTx(ctx, tx, AlertEvaluationArgs{CustomerID: customerID},
		&river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: l.interval}})
	return err
}

type AlertEvaluationWorker struct {
	river.WorkerDefaults[AlertEvaluationArgs]
	service service.AlertService
}

func NewAlertEvaluationWorker(s service.AlertService) *AlertEvaluationWorker {
	return &AlertEvaluationWorker{service: s}
}

func (w *AlertEvaluationWorker) Work(ctx context.Context, job *river.Job[AlertEvaluationArgs]) error {
	return w.service.EvaluateCustomer(ctx, job.Args.CustomerID, time.Now().UTC())
}

// AlertPeriodRolloverArgs resolves open alerts whose period has ended. Customers without
// new spend after midnight are never evaluated, so their alerts need this to close.
type AlertPeriodRolloverArgs struct{}

func (AlertPeriodRolloverArgs) Kind() string { return "alert_period_rollover" }

type AlertPeriodRolloverWorker struct {
	river.WorkerDefaults[AlertPeriodRolloverArgs]
	service service.AlertService
}

func NewAlertPeriodRolloverWorker(s service.AlertService) *AlertPeriodRolloverWorker {
	return &AlertPeriodRolloverWorker{service: s}
}

func (w *AlertPeriodRolloverWorker) Work(ctx context.Context, _ *river.Job[AlertPeriodRolloverArgs]) error {
	return w.service.ResolveEndedPeriods(ctx, time.Now().UTC())
}

// DailySchedule fires every day at Hour:Minute UTC.
type DailySchedule struct {
	Hour, Minute int
}

func (s DailySchedule) Next(current time.Time) time.Time {
	current = current.UTC()
	next := time.Date(current.Year(), current.Month(), current.Day(), s.Hour, s.Minute, 0, 0, time.UTC)
	if !next.After(current) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}
