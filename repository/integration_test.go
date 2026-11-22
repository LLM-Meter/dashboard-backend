//go:build integration

package repository_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

var pool *pgxpool.Pool

// TestMain starts one Postgres container with the real schema for every test in this
// package. Each test creates its own customer, so tests don't share rows.
func TestMain(m *testing.M) {
	os.Exit(runWithPostgres(m))
}

func runWithPostgres(m *testing.M) int {
	ctx := context.Background()
	container, err := postgres.Run(ctx, "postgres:15-alpine",
		postgres.WithDatabase("llm_meter"),
		postgres.WithUsername("postgres"),
		postgres.WithPassword("postgres"),
		postgres.WithInitScripts(filepath.Join("..", "migrations", "init_schema.sql")),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, "start postgres:", err)
		return 1
	}
	defer func() { _ = testcontainers.TerminateContainer(container) }()

	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		fmt.Fprintln(os.Stderr, "connection string:", err)
		return 1
	}
	pool, err = pgxpool.New(ctx, dsn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "connect:", err)
		return 1
	}
	defer pool.Close()
	return m.Run()
}

var customerSeq atomic.Int64

func newCustomer(t *testing.T) *models.Customer {
	t.Helper()
	c := &models.Customer{
		Name:         "Test",
		Email:        fmt.Sprintf("customer-%d-%d@example.com", time.Now().UnixNano(), customerSeq.Add(1)),
		PasswordHash: "x",
		IsActive:     true,
	}
	if err := repository.NewCustomerRepository(pool).CreateWithWatermark(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCustomerRepository(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewCustomerRepository(pool)
	c := newCustomer(t)

	dup := &models.Customer{Name: "Dup", Email: c.Email, PasswordHash: "x", IsActive: true}
	if err := repo.CreateWithWatermark(ctx, dup); !errors.Is(err, repository.ErrConflict) {
		t.Fatalf("duplicate email: err = %v, want ErrConflict", err)
	}

	found, err := repo.FindByEmail(ctx, c.Email)
	if err != nil || found.ID != c.ID {
		t.Fatalf("FindByEmail = %+v, %v", found, err)
	}
	if _, err := repo.FindByID(ctx, -1); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("FindByID(-1) err = %v, want ErrNotFound", err)
	}

	if _, err := repo.RotateAPIKey(ctx, c.ID, repository.HashAPIKey("llm_first"), "llm_first"); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("rotate before create: err = %v, want ErrNotFound", err)
	}
	if _, err := repo.CreateAPIKey(ctx, c.ID, repository.HashAPIKey("llm_first"), "llm_first"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateAPIKey(ctx, c.ID, repository.HashAPIKey("llm_again"), "llm_again"); !errors.Is(err, repository.ErrConflict) {
		t.Fatalf("second create: err = %v, want ErrConflict", err)
	}
	if _, err := repo.RotateAPIKey(ctx, c.ID, repository.HashAPIKey("llm_second"), "llm_second"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.FindByAPIKey(ctx, "llm_first"); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("old key after rotate: err = %v, want ErrNotFound", err)
	}
	if got, err := repo.FindByAPIKey(ctx, "llm_second"); err != nil || got.ID != c.ID {
		t.Fatalf("FindByAPIKey(new) = %+v, %v", got, err)
	}
}

// insertEvents stores events for customerID tagged with provider/model/feature and
// backdates ingested_at past the aggregation's 30-second safety lag.
func insertEvents(t *testing.T, customerID int64, events []testEvent) {
	t.Helper()
	ctx := context.Background()

	aggregators := []*models.Aggregator{}
	for _, name := range []string{"provider", "model", "feature"} {
		metricType := name
		aggregators = append(aggregators, &models.Aggregator{
			Name: name, Type: models.AggregatorTypeMetric, CustomerID: &customerID, MetricType: &metricType,
		})
	}
	if err := repository.NewAggregatorRepository(pool).CreateBulk(ctx, aggregators); err != nil {
		t.Fatal(err)
	}

	rows := make([]*models.UsageEvent, len(events))
	for i, e := range events {
		provider := "openai"
		rows[i] = &models.UsageEvent{
			EventID:     fmt.Sprintf("evt-%d-%d", customerID, customerSeq.Add(1)),
			Timestamp:   e.at,
			Model:       "gpt-4o",
			ProviderID:  &provider,
			CustomerID:  customerID,
			ServiceTier: "standard",
			Cost:        e.cost,
			CostSource:  models.CostSourceClient,
			Currency:    "USD",
			Aggregators: map[string]string{"provider": provider, "model": "gpt-4o", "feature": e.feature},
		}
	}
	if _, err := repository.NewUsageEventRepository(pool).InsertMany(ctx, rows); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		UPDATE llm_meter.usage_events SET ingested_at = NOW() - INTERVAL '1 minute'
		WHERE customer_id = $1 AND ingested_at > NOW() - INTERVAL '1 minute'
	`, customerID); err != nil {
		t.Fatal(err)
	}
}

type testEvent struct {
	at      time.Time
	feature string
	cost    float64
}

func TestAggregationAndCostQueries(t *testing.T) {
	ctx := context.Background()
	c := newCustomer(t)

	today := time.Now().UTC().Truncate(24 * time.Hour)
	yesterday := today.AddDate(0, 0, -1)
	insertEvents(t, c.ID, []testEvent{
		{at: yesterday.Add(time.Hour), feature: "chat", cost: 1.5},
		{at: today.Add(time.Hour), feature: "chat", cost: 2},
		{at: today.Add(2 * time.Hour), feature: "search", cost: 4},
	})

	registered, err := repository.NewAggregatorRepository(pool).GetAll(ctx, c.ID)
	if err != nil || len(registered) != 3 {
		t.Fatalf("aggregators GetAll = %+v, %v; want provider, model, feature", registered, err)
	}

	aggregations := repository.NewAggregationRepository(pool)
	if err := aggregations.AggregateCustomer(ctx, c.ID, nil); err != nil {
		t.Fatal(err)
	}
	// A second run must not double count: the watermark has moved past these events.
	if err := aggregations.AggregateCustomer(ctx, c.ID, nil); err != nil {
		t.Fatal(err)
	}

	queries := repository.NewCostQueryRepository(pool)
	start, end := yesterday.Format(time.DateOnly), today.Format(time.DateOnly)

	daily, err := queries.DailyTotals(ctx, c.ID, start, end, "provider")
	if err != nil {
		t.Fatal(err)
	}
	want := []repository.DailyCost{{Date: start, Cost: 1.5}, {Date: end, Cost: 6}}
	if len(daily) != 2 || daily[0] != want[0] || daily[1] != want[1] {
		t.Fatalf("DailyTotals = %+v, want %+v", daily, want)
	}

	totals, err := queries.TotalsByDimension(ctx, c.ID, start, end, "feature")
	if err != nil {
		t.Fatal(err)
	}
	if len(totals) != 2 || totals[0] != (repository.DimensionTotal{Value: "search", Cost: 4}) || totals[1] != (repository.DimensionTotal{Value: "chat", Cost: 3.5}) {
		t.Fatalf("TotalsByDimension = %+v", totals)
	}

	// Today vs yesterday: chat went 1.5 -> 2, search is new (no delta).
	top, err := queries.TopDimensionValues(ctx, c.ID, end, end, "feature")
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 2 || top[0].Value != "search" || top[0].Delta != nil || top[1].Value != "chat" ||
		top[1].Delta == nil || fmt.Sprintf("%.4f", *top[1].Delta) != "0.3333" {
		t.Fatalf("TopDimensionValues = %+v", top)
	}

	byDim, err := queries.DailyByDimension(ctx, c.ID, start, end, "feature")
	if err != nil {
		t.Fatal(err)
	}
	if len(byDim) != 3 {
		t.Fatalf("DailyByDimension = %+v, want 3 rows", byDim)
	}
}

func TestPartitionRepository(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewPartitionRepository(pool)
	month := time.Date(2035, 3, 1, 0, 0, 0, 0, time.UTC)

	for _, table := range []string{repository.UsageEventsTable, repository.DailyCostAggregationsTable} {
		name := repository.PartitionName(table, month)
		if err := repo.EnsureMonth(ctx, table, month); err != nil {
			t.Fatal(err)
		}
		if err := repo.EnsureMonth(ctx, table, month); err != nil {
			t.Fatalf("EnsureMonth must be idempotent: %v", err)
		}
		if !contains(t, repo, table, name) {
			t.Fatalf("%s missing after EnsureMonth", name)
		}
		if err := repo.Drop(ctx, name); err != nil {
			t.Fatal(err)
		}
		if contains(t, repo, table, name) {
			t.Fatalf("%s still present after Drop", name)
		}
	}
}

func contains(t *testing.T, repo repository.PartitionRepository, table, name string) bool {
	t.Helper()
	partitions, err := repo.List(context.Background(), table)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range partitions {
		if p == name {
			return true
		}
	}
	return false
}
