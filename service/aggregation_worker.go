package service

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
)

type AggregationWorker struct {
	river.WorkerDefaults[AggregationJobArgs]
	db *pgxpool.Pool
}

func NewAggregationWorker(db *pgxpool.Pool) *AggregationWorker {
	return &AggregationWorker{db: db}
}

func (w *AggregationWorker) Work(ctx context.Context, job *river.Job[AggregationJobArgs]) error {
	return nil
}
