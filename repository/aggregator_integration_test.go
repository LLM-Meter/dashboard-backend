//go:build integration

package repository_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/LLM-Meter/dashboard-backend/repository"
)

func TestDimensionValues(t *testing.T) {
	ctx := context.Background()
	c := newCustomer(t)
	other := newCustomer(t)

	today := time.Now().UTC().Truncate(24 * time.Hour)
	insertEvents(t, c.ID, []testEvent{
		{at: today.AddDate(0, 0, -1).Add(time.Hour), feature: "search", cost: 1},
		{at: today.Add(time.Hour), feature: "chat", cost: 2},
	})
	insertEvents(t, other.ID, []testEvent{{at: today.Add(time.Hour), feature: "other-customer", cost: 1}})
	aggregations := repository.NewAggregationRepository(pool)
	for _, id := range []int64{c.ID, other.ID} {
		if err := aggregations.AggregateCustomer(ctx, id, nil); err != nil {
			t.Fatal(err)
		}
	}

	for _, row := range []struct {
		daysAgo int
		value   string
	}{{89, "edge"}, {90, "too-old"}} {
		date := today.AddDate(0, 0, -row.daysAgo)
		if err := repository.NewPartitionRepository(pool).EnsureMonth(ctx, "daily_cost_aggregations", date); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO llm_meter.daily_cost_aggregations (customer_id, date, aggregator_name, aggregator_value, cost)
			VALUES ($1, $2::date, 'feature', $3, 1)
		`, c.ID, date.Format(time.DateOnly), row.value); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `
		UPDATE llm_meter.aggregators SET possible_values = ARRAY['agent', 'chat', '']
		WHERE customer_id = $1 AND name = 'feature'
	`, c.ID); err != nil {
		t.Fatal(err)
	}

	repo := repository.NewAggregatorRepository(pool)
	tests := []struct {
		name      string
		dimension string
		limit     int
		want      []string
	}{
		{"aggregations and possible values, sorted and de-duplicated", "feature", 500, []string{"agent", "chat", "edge", "search"}},
		{"limit", "feature", 2, []string{"agent", "chat"}},
		{"provider", "provider", 500, []string{"openai"}},
		{"unknown name", "team", 500, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := repo.DimensionValues(ctx, c.ID, tt.dimension, tt.limit)
			if err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("DimensionValues(%s, %d) = %#v, %v; want %#v", tt.dimension, tt.limit, got, err, tt.want)
			}
		})
	}
}
