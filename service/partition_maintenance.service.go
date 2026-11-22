package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/LLM-Meter/dashboard-backend/repository"
)

type MaintenanceConfig struct {
	UsageEventsRetentionMonths int
	DailyCostRetentionMonths   int
	PartitionsAheadCount       int
}

// PartitionMaintenanceService drops monthly partitions past retention and makes sure
// upcoming months exist before data arrives for them.
type PartitionMaintenanceService struct {
	repo   repository.PartitionRepository
	config MaintenanceConfig
	now    func() time.Time
}

func NewPartitionMaintenanceService(repo repository.PartitionRepository, config MaintenanceConfig) *PartitionMaintenanceService {
	return &PartitionMaintenanceService{repo: repo, config: config, now: time.Now}
}

// Run maintains every partitioned table. It keeps going after a per-partition failure and
// returns all failures joined.
func (s *PartitionMaintenanceService) Run(ctx context.Context) error {
	currentMonth := monthStart(s.now())
	return errors.Join(
		// usage_events keeps last month open for late-arriving events.
		s.maintain(ctx, repository.UsageEventsTable, s.config.UsageEventsRetentionMonths, currentMonth, -1, 3),
		s.maintain(ctx, repository.DailyCostAggregationsTable, s.config.DailyCostRetentionMonths, currentMonth, 0, s.config.PartitionsAheadCount),
	)
}

// maintain drops table's partitions older than retentionMonths and ensures the months
// in [currentMonth+fromOffset, currentMonth+toOffset) exist.
func (s *PartitionMaintenanceService) maintain(ctx context.Context, table string, retentionMonths int, currentMonth time.Time, fromOffset, toOffset int) error {
	partitions, err := s.repo.List(ctx, table)
	if err != nil {
		return err
	}

	var errs []error
	dropBefore := s.now().UTC().AddDate(0, -retentionMonths, 0)
	dropped := 0
	for _, partition := range partitions {
		month, err := repository.ParsePartitionMonth(partition)
		if err != nil || !month.Before(dropBefore) {
			continue
		}
		if err := s.repo.Drop(ctx, partition); err != nil {
			errs = append(errs, err)
			continue
		}
		dropped++
	}

	created := 0
	existing := make(map[string]bool, len(partitions))
	for _, p := range partitions {
		existing[p] = true
	}
	for offset := fromOffset; offset < toOffset; offset++ {
		month := currentMonth.AddDate(0, offset, 0)
		if existing[repository.PartitionName(table, month)] {
			continue
		}
		if err := s.repo.EnsureMonth(ctx, table, month); err != nil {
			errs = append(errs, err)
			continue
		}
		created++
	}

	slog.InfoContext(ctx, "partition maintenance",
		"table", table, "dropped", dropped, "created", created, "retention_months", retentionMonths)
	if len(errs) > 0 {
		return fmt.Errorf("maintain %s: %w", table, errors.Join(errs...))
	}
	return nil
}

func monthStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}
