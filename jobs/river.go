// Package jobs holds River background jobs and the River client setup.
package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

type Config struct {
	AggregationInterval time.Duration
	MaintenanceSchedule MonthlySchedule
	Logger              *slog.Logger
}

type Workers struct {
	Aggregation          *AggregationWorker
	AggregationFanout    *AggregationFanoutWorker
	PartitionMaintenance *PartitionMaintenanceWorker
	AlertEvaluation      *AlertEvaluationWorker
	AlertPeriodRollover  *AlertPeriodRolloverWorker
}

// NewClient migrates River's schema and returns a client (not yet started) with every
// worker and periodic job registered.
func NewClient(ctx context.Context, pool *pgxpool.Pool, w Workers, cfg Config) (*river.Client[pgx.Tx], error) {
	driver := riverpgxv5.New(pool)
	migrator, err := rivermigrate.New(driver, &rivermigrate.Config{Logger: cfg.Logger})
	if err != nil {
		return nil, fmt.Errorf("failed to create River migrator: %w", err)
	}
	if _, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, &rivermigrate.MigrateOpts{}); err != nil {
		return nil, fmt.Errorf("failed to run River migrations: %w", err)
	}

	workers := river.NewWorkers()
	river.AddWorker(workers, w.Aggregation)
	river.AddWorker(workers, w.AggregationFanout)
	river.AddWorker(workers, w.PartitionMaintenance)
	river.AddWorker(workers, w.AlertEvaluation)
	river.AddWorker(workers, w.AlertPeriodRollover)

	return river.NewClient(driver, &river.Config{
		Logger: cfg.Logger,
		Queues: map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: 10},
		},
		Workers: workers,
		PeriodicJobs: []*river.PeriodicJob{
			river.NewPeriodicJob(
				river.PeriodicInterval(cfg.AggregationInterval),
				func() (river.JobArgs, *river.InsertOpts) { return AggregationFanoutArgs{}, nil },
				&river.PeriodicJobOpts{RunOnStart: true},
			),
			// Not RunOnStart: maintenance drops partitions past retention, which must
			// only happen on schedule, not on every deploy.
			river.NewPeriodicJob(
				cfg.MaintenanceSchedule,
				func() (river.JobArgs, *river.InsertOpts) { return PartitionMaintenanceArgs{}, nil },
				nil,
			),
			// RunOnStart is safe: resolving ended periods is idempotent.
			river.NewPeriodicJob(
				DailySchedule{Hour: 0, Minute: 5},
				func() (river.JobArgs, *river.InsertOpts) { return AlertPeriodRolloverArgs{}, nil },
				&river.PeriodicJobOpts{RunOnStart: true},
			),
		},
	})
}
