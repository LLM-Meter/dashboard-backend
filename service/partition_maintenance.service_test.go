package service

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/LLM-Meter/dashboard-backend/repository"
)

type fakePartitionRepo struct {
	partitions map[string][]string
	created    []string
	dropped    []string
	failCreate string
}

func (f *fakePartitionRepo) List(_ context.Context, table string) ([]string, error) {
	return f.partitions[table], nil
}

func (f *fakePartitionRepo) EnsureMonth(_ context.Context, table string, month time.Time) error {
	name := repository.PartitionName(table, month)
	if name == f.failCreate {
		return errors.New("boom")
	}
	f.created = append(f.created, name)
	return nil
}

func (f *fakePartitionRepo) Drop(_ context.Context, partition string) error {
	f.dropped = append(f.dropped, partition)
	return nil
}

func TestPartitionMaintenanceRun(t *testing.T) {
	repo := &fakePartitionRepo{partitions: map[string][]string{
		repository.UsageEventsTable:           {"usage_events_2026_04", "usage_events_2026_05", "usage_events_2026_10", "usage_events_2026_11"},
		repository.DailyCostAggregationsTable: {"daily_cost_aggregations_2025_10", "daily_cost_aggregations_2025_11", "daily_cost_aggregations_2026_11"},
	}}
	svc := NewPartitionMaintenanceService(repo, MaintenanceConfig{
		UsageEventsRetentionMonths: 6,
		DailyCostRetentionMonths:   12,
		PartitionsAheadCount:       3,
	})
	svc.now = func() time.Time { return time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC) }

	if err := svc.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	sort.Strings(repo.dropped)
	// Cutoff is 2026-05-22 for events and 2025-11-22 for aggregations; a month is dropped
	// when its first day is before the cutoff.
	wantDropped := []string{"daily_cost_aggregations_2025_10", "daily_cost_aggregations_2025_11", "usage_events_2026_04", "usage_events_2026_05"}
	if !reflect.DeepEqual(repo.dropped, wantDropped) {
		t.Errorf("dropped = %v, want %v", repo.dropped, wantDropped)
	}

	sort.Strings(repo.created)
	wantCreated := []string{"daily_cost_aggregations_2026_12", "daily_cost_aggregations_2027_01", "usage_events_2026_12", "usage_events_2027_01"}
	if !reflect.DeepEqual(repo.created, wantCreated) {
		t.Errorf("created = %v, want %v", repo.created, wantCreated)
	}
}

func TestPartitionMaintenanceContinuesAfterFailure(t *testing.T) {
	repo := &fakePartitionRepo{failCreate: "usage_events_2026_12"}
	svc := NewPartitionMaintenanceService(repo, MaintenanceConfig{PartitionsAheadCount: 1, UsageEventsRetentionMonths: 6, DailyCostRetentionMonths: 12})
	svc.now = func() time.Time { return time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC) }

	err := svc.Run(context.Background())
	if err == nil {
		t.Fatal("expected the failed partition to be reported")
	}
	sort.Strings(repo.created)
	want := []string{"daily_cost_aggregations_2026_11", "usage_events_2026_10", "usage_events_2026_11", "usage_events_2027_01"}
	if !reflect.DeepEqual(repo.created, want) {
		t.Errorf("created = %v, want %v", repo.created, want)
	}
}
