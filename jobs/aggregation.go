package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/LLM-Meter/dashboard-backend/repository"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
)

// AggregationArgs rolls up one customer's new usage events.
type AggregationArgs struct {
	CustomerID int64 `json:"customer_id"`
}

func (AggregationArgs) Kind() string { return "daily_cost_aggregation" }

type AggregationWorker struct {
	river.WorkerDefaults[AggregationArgs]
	repo repository.AggregationRepository
}

func NewAggregationWorker(repo repository.AggregationRepository) *AggregationWorker {
	return &AggregationWorker{repo: repo}
}

func (w *AggregationWorker) Work(ctx context.Context, job *river.Job[AggregationArgs]) error {
	return w.repo.AggregateCustomer(ctx, job.Args.CustomerID, nil)
}

// AggregationFanoutArgs enqueues one AggregationArgs job per customer. It runs as a
// periodic job, so only the elected River leader schedules it.
type AggregationFanoutArgs struct{}

func (AggregationFanoutArgs) Kind() string { return "daily_cost_aggregation_fanout" }

type AggregationFanoutWorker struct {
	river.WorkerDefaults[AggregationFanoutArgs]
	watermarks repository.AggregationWatermarkRepository
	interval   time.Duration
}

func NewAggregationFanoutWorker(watermarks repository.AggregationWatermarkRepository, interval time.Duration) *AggregationFanoutWorker {
	return &AggregationFanoutWorker{watermarks: watermarks, interval: interval}
}

func (w *AggregationFanoutWorker) Work(ctx context.Context, _ *river.Job[AggregationFanoutArgs]) error {
	customerIDs, err := w.watermarks.GetCustomerIDs(ctx, repository.DailyCostAggregationName)
	if err != nil {
		return err
	}

	client := river.ClientFromContext[pgx.Tx](ctx)
	// River's default ByState is kept: customizing it falls back to a slow deprecated unique path in v0.14.
	opts := &river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: w.interval}}

	var errs []error
	enqueued := 0
	for _, customerID := range customerIDs {
		result, err := client.Insert(ctx, AggregationArgs{CustomerID: customerID}, opts)
		if err != nil {
			errs = append(errs, fmt.Errorf("customer %d: %w", customerID, err))
			continue
		}
		if !result.UniqueSkippedAsDuplicate {
			enqueued++
		}
	}

	slog.InfoContext(ctx, "aggregation fanout", "customers", len(customerIDs), "enqueued", enqueued, "failed", len(errs))
	return errors.Join(errs...)
}
