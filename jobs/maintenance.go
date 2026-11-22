package jobs

import (
	"context"
	"time"

	"github.com/LLM-Meter/dashboard-backend/service"
	"github.com/riverqueue/river"
)

type PartitionMaintenanceArgs struct{}

func (PartitionMaintenanceArgs) Kind() string { return "partition_maintenance" }

type PartitionMaintenanceWorker struct {
	river.WorkerDefaults[PartitionMaintenanceArgs]
	service *service.PartitionMaintenanceService
}

func NewPartitionMaintenanceWorker(service *service.PartitionMaintenanceService) *PartitionMaintenanceWorker {
	return &PartitionMaintenanceWorker{service: service}
}

func (w *PartitionMaintenanceWorker) Work(ctx context.Context, _ *river.Job[PartitionMaintenanceArgs]) error {
	return w.service.Run(ctx)
}

// MonthlySchedule fires once a month on Day at Hour:00 UTC. Days past a month's end
// (e.g. 31 in April) fire on that month's last day.
type MonthlySchedule struct {
	Day  int
	Hour int
}

func (s MonthlySchedule) Next(current time.Time) time.Time {
	current = current.UTC()
	for offset := 0; ; offset++ {
		first := time.Date(current.Year(), current.Month()+time.Month(offset), 1, 0, 0, 0, 0, time.UTC)
		lastDay := first.AddDate(0, 1, -1).Day()
		day := min(max(s.Day, 1), lastDay)
		next := time.Date(first.Year(), first.Month(), day, s.Hour, 0, 0, 0, time.UTC)
		if next.After(current) {
			return next
		}
	}
}
