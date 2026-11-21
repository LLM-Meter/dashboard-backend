package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

type fakeUsageEventRepo struct {
	existing map[string]repository.InsertResult
	inserted []*models.UsageEvent
}

func (f *fakeUsageEventRepo) InsertMany(ctx context.Context, events []*models.UsageEvent) ([]repository.InsertResult, error) {
	results := make([]repository.InsertResult, len(events))
	for i, e := range events {
		if res, ok := f.existing[e.EventID]; ok {
			results[i] = res
			continue
		}
		f.inserted = append(f.inserted, e)
		results[i] = repository.InsertResult{Inserted: true, Cost: e.Cost, CostSource: e.CostSource, PricedModel: e.PricedModel}
	}
	return results, nil
}

func (f *fakeUsageEventRepo) ListUnpricedModels(ctx context.Context, customerID int64, start, end string) ([]dtos.UnpricedModel, error) {
	return nil, nil
}

type fakeAggregatorRepo struct {
	repository.AggregatorRepository
	created []*models.Aggregator
}

func (f *fakeAggregatorRepo) CreateBulk(ctx context.Context, aggregators []*models.Aggregator) error {
	f.created = append(f.created, aggregators...)
	return nil
}

func newTestUsageEventService(repo *fakeUsageEventRepo, aggRepo *fakeAggregatorRepo) *usageEventService {
	cached := 0.30
	write := 3.75
	write1h := 6.00
	pricing := NewPricingService(&fakeModelLister{rows: []*models.LLMModel{{
		Provider: "anthropic", Model: "claude-sonnet-4-5", InputCostPer1M: 3, OutputCostPer1M: 15,
		CachedInputCostPer1M: &cached, CacheWriteCostPer1M: &write, CacheWrite1hCostPer1M: &write1h,
		BatchMultiplier: 0.5, EffectiveFrom: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
	}}})
	return &usageEventService{
		repo:           repo,
		aggregatorRepo: aggRepo,
		pricing:        pricing,
		now:            func() time.Time { return validationNow },
	}
}

func TestCreateEventPricing(t *testing.T) {
	repo := &fakeUsageEventRepo{}
	svc := newTestUsageEventService(repo, &fakeAggregatorRepo{})
	ctx := context.Background()

	res, errs, err := svc.CreateEvent(ctx, 1, &dtos.CreateUsageEventRequest{
		EventID:  strPtr("evt_a"),
		Provider: "anthropic",
		Model:    "claude-sonnet-4-5-20250929",
		Usage:    json.RawMessage(`{"input_tokens": 1200, "cache_creation_input_tokens": 2000, "cache_read_input_tokens": 8000, "output_tokens": 450}`),
		Aggregators: map[string]dtos.Aggregator{
			"feature": {Value: "chat"},
		},
	})
	if err != nil || len(errs) > 0 {
		t.Fatalf("unexpected err=%v errs=%+v", err, errs)
	}
	if res.Status != dtos.UsageEventStatusAccepted || *res.Cost != 0.02025 || *res.CostSource != models.CostSourceComputed || *res.PricedModel != "claude-sonnet-4-5" {
		t.Fatalf("unexpected result %+v", res)
	}
	if res.Index != nil {
		t.Fatalf("single event result must not have an index")
	}
	got := repo.inserted[0].Aggregators
	if got["model"] != "claude-sonnet-4-5" || got["provider"] != "anthropic" || got["feature"] != "chat" {
		t.Fatalf("unexpected aggregators %+v", got)
	}

	res, _, err = svc.CreateEvent(ctx, 1, &dtos.CreateUsageEventRequest{
		Provider: "openai",
		Model:    "Brand-New-Model",
		Usage:    json.RawMessage(`{"prompt_tokens": 10}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if *res.Cost != 0 || *res.CostSource != models.CostSourceUnpriced || res.PricedModel != nil {
		t.Fatalf("unexpected unpriced result %+v", res)
	}
	if repo.inserted[1].Aggregators["model"] != "brand-new-model" {
		t.Fatalf("unpriced model aggregator should be lower-cased raw model, got %q", repo.inserted[1].Aggregators["model"])
	}

	res, _, err = svc.CreateEvent(ctx, 1, &dtos.CreateUsageEventRequest{
		Provider: "anthropic",
		Model:    "claude-sonnet-4-5",
		Usage:    json.RawMessage(`{"input_tokens": 10}`),
		Cost:     floatPtr(1.5),
	})
	if err != nil {
		t.Fatal(err)
	}
	if *res.Cost != 1.5 || *res.CostSource != models.CostSourceClient || res.PricedModel == nil || *res.PricedModel != "claude-sonnet-4-5" {
		t.Fatalf("unexpected client-cost result %+v", res)
	}
}

func TestCreateEventsBatch(t *testing.T) {
	stored := "claude-sonnet-4-5"
	repo := &fakeUsageEventRepo{existing: map[string]repository.InsertResult{
		"evt_old": {Inserted: false, Cost: 0.5, CostSource: models.CostSourceComputed, PricedModel: &stored},
	}}
	aggRepo := &fakeAggregatorRepo{}
	svc := newTestUsageEventService(repo, aggRepo)

	ts := `"2026-11-21T09:00:00Z"`
	raw := []json.RawMessage{
		json.RawMessage(`{"event_id": "evt_a", "timestamp": ` + ts + `, "provider": "anthropic", "model": "claude-sonnet-4-5", "usage": {"input_tokens": 1000000}, "aggregators": {"team": {"value": "a", "metric_type": "first"}}}`),
		json.RawMessage(`{"event_id": "evt_bad", "provider": "anthropic", "model": "claude-sonnet-4-5"}`),
		json.RawMessage(`{"event_id": "evt_a", "timestamp": ` + ts + `, "provider": "anthropic", "model": "claude-sonnet-4-5", "usage": {"input_tokens": 5}}`),
		json.RawMessage(`{"event_id": "evt_old", "provider": "anthropic", "model": "claude-sonnet-4-5", "usage": {"input_tokens": 5}}`),
		json.RawMessage(`"not an object"`),
		json.RawMessage(`{"event_id": "evt_b", "provider": "anthropic", "model": "claude-sonnet-4-5", "usage": {"input_tokens": 1}, "aggregators": {"team": {"value": "b", "metric_type": "second"}}}`),
	}

	resp, err := svc.CreateEvents(context.Background(), 1, raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Results) != len(raw) {
		t.Fatalf("want %d results, got %d", len(raw), len(resp.Results))
	}
	if resp.Accepted != 2 || resp.Duplicates != 2 || resp.Rejected != 2 {
		t.Fatalf("unexpected counts accepted=%d duplicates=%d rejected=%d", resp.Accepted, resp.Duplicates, resp.Rejected)
	}

	wantStatus := []string{"accepted", "rejected", "duplicate", "duplicate", "rejected", "accepted"}
	for i, r := range resp.Results {
		if r.Index == nil || *r.Index != i {
			t.Errorf("result %d has index %v", i, r.Index)
		}
		if r.Status != wantStatus[i] {
			t.Errorf("result %d status = %s, want %s", i, r.Status, wantStatus[i])
		}
	}
	if *resp.Results[0].Cost != 3 || *resp.Results[2].Cost != 3 {
		t.Errorf("in-batch duplicate must report the first event's cost, got %v and %v", *resp.Results[0].Cost, *resp.Results[2].Cost)
	}
	if *resp.Results[3].Cost != 0.5 {
		t.Errorf("stored duplicate must report the stored cost, got %v", *resp.Results[3].Cost)
	}
	if resp.Results[1].Errors[0].Field != "usage" {
		t.Errorf("want usage error, got %+v", resp.Results[1].Errors)
	}
	if *resp.Results[1].EventID != "evt_bad" || resp.Results[4].EventID != nil {
		t.Errorf("rejected results should echo event_id when parseable")
	}
	if len(repo.inserted) != 2 {
		t.Errorf("want 2 inserted rows, got %d", len(repo.inserted))
	}

	var team *models.Aggregator
	for _, a := range aggRepo.created {
		if a.Name == "team" {
			if team != nil {
				t.Fatalf("aggregator team registered twice")
			}
			team = a
		}
	}
	if team == nil || team.MetricType == nil || *team.MetricType != "first" {
		t.Fatalf("first metric_type must win, got %+v", team)
	}
}
