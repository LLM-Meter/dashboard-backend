package repository

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Monthly-partitioned tables in the llm_meter schema. Partitions are named
// <table>_YYYY_MM and cover one UTC calendar month.
const (
	UsageEventsTable           = "usage_events"
	DailyCostAggregationsTable = "daily_cost_aggregations"
)

type partitionSpec struct {
	boundFormat string
	indexes     []partitionIndex
}

type partitionIndex struct {
	suffix     string
	definition string
}

var partitionSpecs = map[string]partitionSpec{
	UsageEventsTable: {
		boundFormat: "2006-01-02 15:04:05-07",
		indexes: []partitionIndex{
			{suffix: "_customer_idx", definition: "(customer_id)"},
			{suffix: "_agg_idx", definition: "USING GIN (aggregators jsonb_path_ops)"},
		},
	},
	DailyCostAggregationsTable: {
		boundFormat: time.DateOnly,
		indexes: []partitionIndex{
			{suffix: "_cust_date_idx", definition: "(customer_id, date)"},
			{suffix: "_agg_name_idx", definition: "(aggregator_name)"},
		},
	},
}

type PartitionRepository interface {
	// List returns the names of table's monthly partitions, oldest first.
	List(ctx context.Context, table string) ([]string, error)
	// EnsureMonth creates table's partition for month (and its indexes) if missing.
	EnsureMonth(ctx context.Context, table string, month time.Time) error
	// Drop drops a partition by name.
	Drop(ctx context.Context, partition string) error
}

type partitionRepository struct {
	db *pgxpool.Pool
}

func NewPartitionRepository(db *pgxpool.Pool) PartitionRepository {
	return &partitionRepository{db: db}
}

func PartitionName(table string, month time.Time) string {
	return fmt.Sprintf("%s_%s", table, month.Format("2006_01"))
}

// ParsePartitionMonth returns the month a <table>_YYYY_MM partition covers.
func ParsePartitionMonth(partition string) (time.Time, error) {
	parts := strings.Split(partition, "_")
	if len(parts) < 3 {
		return time.Time{}, fmt.Errorf("invalid partition name %q", partition)
	}
	return time.Parse("2006_01", parts[len(parts)-2]+"_"+parts[len(parts)-1])
}

func (r *partitionRepository) List(ctx context.Context, table string) ([]string, error) {
	rows, err := r.db.Query(ctx, `
		SELECT c.relname
		FROM pg_inherits i
		JOIN pg_class c ON c.oid = i.inhrelid
		JOIN pg_class p ON p.oid = i.inhparent
		JOIN pg_namespace n ON n.oid = p.relnamespace
		WHERE n.nspname = 'llm_meter' AND p.relname = $1
		ORDER BY c.relname
	`, table)
	if err != nil {
		return nil, fmt.Errorf("failed to list partitions of %s: %w", table, err)
	}
	defer rows.Close()

	var partitions []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("failed to scan partition name: %w", err)
		}
		partitions = append(partitions, name)
	}
	return partitions, rows.Err()
}

func (r *partitionRepository) EnsureMonth(ctx context.Context, table string, month time.Time) error {
	spec, ok := partitionSpecs[table]
	if !ok {
		return fmt.Errorf("%s is not a partitioned table", table)
	}

	start := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	name := PartitionName(table, start)
	partition := pgx.Identifier{"llm_meter", name}.Sanitize()

	if _, err := r.db.Exec(ctx, fmt.Sprintf(
		`CREATE TABLE IF NOT EXISTS %s PARTITION OF %s FOR VALUES FROM ('%s') TO ('%s')`,
		partition, pgx.Identifier{"llm_meter", table}.Sanitize(),
		start.Format(spec.boundFormat), end.Format(spec.boundFormat),
	)); err != nil {
		return fmt.Errorf("failed to create partition %s: %w", name, err)
	}

	for _, idx := range spec.indexes {
		if _, err := r.db.Exec(ctx, fmt.Sprintf(
			`CREATE INDEX IF NOT EXISTS %s ON %s %s`,
			pgx.Identifier{name + idx.suffix}.Sanitize(), partition, idx.definition,
		)); err != nil {
			return fmt.Errorf("failed to create index %s%s: %w", name, idx.suffix, err)
		}
	}
	return nil
}

func (r *partitionRepository) Drop(ctx context.Context, partition string) error {
	if _, err := r.db.Exec(ctx, "DROP TABLE IF EXISTS "+pgx.Identifier{"llm_meter", partition}.Sanitize()); err != nil {
		return fmt.Errorf("failed to drop partition %s: %w", partition, err)
	}
	return nil
}
