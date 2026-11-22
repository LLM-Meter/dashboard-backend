//go:build integration

package repository_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

func TestDashboardWidgetRepository(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewDashboardWidgetRepository(pool)
	c := newCustomer(t)

	card := &models.DashboardWidget{CustomerID: c.ID, Kind: "overview_card", Type: "provider", Name: "OpenAI", Settings: models.WidgetSettings{Provider: "openai"}}
	graph := &models.DashboardWidget{CustomerID: c.ID, Kind: "timeseries_graph", Type: "by_dimension", Name: "By feature", Settings: models.WidgetSettings{Dimension: "feature"}}
	for _, w := range []*models.DashboardWidget{card, graph} {
		if err := repo.Create(ctx, w, nil); err != nil {
			t.Fatal(err)
		}
	}
	if card.Index != 0 || graph.Index != 0 {
		t.Fatalf("indexes = %d, %d; each kind numbers its own positions from 0", card.Index, graph.Index)
	}

	second := &models.DashboardWidget{CustomerID: c.ID, Kind: "overview_card", Type: "dimension", Name: "Features", Settings: models.WidgetSettings{Dimension: "feature"}}
	if err := repo.Create(ctx, second, nil); err != nil || second.Index != 1 {
		t.Fatalf("second card: index %d, err %v; want 1", second.Index, err)
	}
	taken := 1
	dup := &models.DashboardWidget{CustomerID: c.ID, Kind: "overview_card", Type: "provider", Name: "Dup", Settings: models.WidgetSettings{Provider: "anthropic"}}
	if err := repo.Create(ctx, dup, &taken); !errors.Is(err, repository.ErrConflict) {
		t.Fatalf("taken position: err = %v, want ErrConflict", err)
	}

	all, err := repo.GetAll(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 || all[0].ID != card.ID || all[1].ID != second.ID || all[2].ID != graph.ID {
		t.Fatalf("GetAll order = %+v, want card, second, graph", all)
	}

	got, err := repo.Get(ctx, graph.ID, c.ID)
	if err != nil || got.Settings != graph.Settings || got.Kind != graph.Kind || got.Type != graph.Type {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	other := newCustomer(t)
	if _, err := repo.Get(ctx, graph.ID, other.ID); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("Get as another customer: err = %v, want ErrNotFound", err)
	}

	if err := repo.Delete(ctx, graph.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, graph.ID, c.ID); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("second delete: err = %v, want ErrNotFound", err)
	}
}

// TestSchemaMigratesLegacyWidgetTables recreates the per-kind tables that existed before
// dashboard_widgets, re-runs init_schema.sql, and checks the rows were moved.
func TestSchemaMigratesLegacyWidgetTables(t *testing.T) {
	ctx := context.Background()
	c := newCustomer(t)

	legacy := `
		CREATE TABLE llm_meter.overview_cards (
			id BIGSERIAL PRIMARY KEY, customer_id BIGINT NOT NULL, card_type VARCHAR(50) NOT NULL,
			card_name VARCHAR(255) NOT NULL, provider_name VARCHAR(64), group_by_dimension VARCHAR(255),
			index INTEGER NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW());
		CREATE TABLE llm_meter.timeseries_graphs (
			id BIGSERIAL PRIMARY KEY, customer_id BIGINT NOT NULL, graph_name VARCHAR(255) NOT NULL,
			group_by_dimension VARCHAR(255), index INTEGER NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW());
		CREATE TABLE llm_meter.top_cost_by_dimension_graphs (
			id BIGSERIAL PRIMARY KEY, customer_id BIGINT NOT NULL, graph_name VARCHAR(255) NOT NULL,
			group_by_dimension VARCHAR(255) NOT NULL, index INTEGER NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW());`
	if _, err := pool.Exec(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO llm_meter.overview_cards (customer_id, card_type, card_name, provider_name, group_by_dimension, index) VALUES
			($1, 'provider', 'OpenAI spend', 'openai', NULL, 0),
			($1, 'dimension', 'Top features', NULL, 'feature', 1);
		`, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO llm_meter.timeseries_graphs (customer_id, graph_name, group_by_dimension, index) VALUES
			($1, 'Total', NULL, 0),
			($1, 'Cost by Feature', 'feature', 1);
		`, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO llm_meter.top_cost_by_dimension_graphs (customer_id, graph_name, group_by_dimension, index) VALUES
			($1, 'Top Cost by Model', 'model', 0);
		`, c.ID); err != nil {
		t.Fatal(err)
	}

	schema, err := os.ReadFile(filepath.Join("..", "migrations", "init_schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	for run := 0; run < 2; run++ {
		if _, err := pool.Exec(ctx, string(schema)); err != nil {
			t.Fatalf("init_schema.sql run %d: %v", run+1, err)
		}
	}

	for _, table := range []string{"overview_cards", "timeseries_graphs", "top_cost_by_dimension_graphs"} {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT to_regclass('llm_meter.' || $1) IS NOT NULL`, table).Scan(&exists); err != nil || exists {
			t.Fatalf("%s still exists (err %v)", table, err)
		}
	}

	widgets, err := repository.NewDashboardWidgetRepository(pool).GetAll(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		kind, typ, name string
		settings        models.WidgetSettings
		index           int
	}
	got := make([]row, len(widgets))
	for i, w := range widgets {
		got[i] = row{string(w.Kind), string(w.Type), w.Name, w.Settings, w.Index}
	}
	want := []row{
		{"overview_card", "provider", "OpenAI spend", models.WidgetSettings{Provider: "openai"}, 0},
		{"overview_card", "dimension", "Top features", models.WidgetSettings{Dimension: "feature"}, 1},
		{"timeseries_graph", "by_dimension", "Cost by Feature", models.WidgetSettings{Dimension: "feature"}, 1},
		{"top_cost_by_dimension_graph", "top_cost_by_dimension", "Top Cost by Model", models.WidgetSettings{Dimension: "model"}, 0},
	}
	if len(got) != len(want) {
		t.Fatalf("migrated widgets = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("migrated widget %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
