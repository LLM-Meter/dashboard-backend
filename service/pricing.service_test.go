package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/LLM-Meter/dashboard-backend/models"
)

type fakeModelLister struct {
	rows  []*models.LLMModel
	err   error
	calls int
}

func (f *fakeModelLister) ListAll(ctx context.Context) ([]*models.LLMModel, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.rows, nil
}

func ts(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func tsPtr(s string) *time.Time {
	t := ts(s)
	return &t
}

func priceRow(provider, model string, input float64, from string, to *time.Time) *models.LLMModel {
	return &models.LLMModel{
		Provider: provider, Model: model, InputCostPer1M: input, OutputCostPer1M: input * 4,
		BatchMultiplier: 0.5, EffectiveFrom: ts(from), EffectiveTo: to,
	}
}

func TestPricingServiceResolve(t *testing.T) {
	at := ts("2026-11-21T10:00:00Z")
	tests := []struct {
		name      string
		rows      []*models.LLMModel
		provider  string
		model     string
		at        time.Time
		wantModel string
		wantInput float64
	}{
		{
			name:      "P1 dated snapshot resolves by prefix",
			rows:      []*models.LLMModel{priceRow("openai", "gpt-4o", 2.5, "2025-01-01T00:00:00Z", nil)},
			provider:  "openai",
			model:     "gpt-4o-2024-08-06",
			at:        at,
			wantModel: "gpt-4o",
		},
		{
			name: "P2 longest prefix wins",
			rows: []*models.LLMModel{
				priceRow("openai", "gpt-4o", 2.5, "2025-01-01T00:00:00Z", nil),
				priceRow("openai", "gpt-4o-mini", 0.15, "2025-01-01T00:00:00Z", nil),
			},
			provider:  "openai",
			model:     "gpt-4o-mini-2024-07-18",
			at:        at,
			wantModel: "gpt-4o-mini",
		},
		{
			name:     "P3 prefix requires a dash",
			rows:     []*models.LLMModel{priceRow("openai", "gpt-4o", 2.5, "2025-01-01T00:00:00Z", nil)},
			provider: "openai",
			model:    "gpt-4oxyz",
			at:       at,
		},
		{
			name: "P4 version before boundary",
			rows: []*models.LLMModel{
				priceRow("openai", "gpt-4o", 3.0, "2026-12-01T00:00:00Z", nil),
				priceRow("openai", "gpt-4o", 2.5, "2025-01-01T00:00:00Z", tsPtr("2026-12-01T00:00:00Z")),
			},
			provider:  "openai",
			model:     "gpt-4o",
			at:        ts("2026-11-30T00:00:00Z"),
			wantModel: "gpt-4o",
			wantInput: 2.5,
		},
		{
			name: "P4 version at boundary",
			rows: []*models.LLMModel{
				priceRow("openai", "gpt-4o", 3.0, "2026-12-01T00:00:00Z", nil),
				priceRow("openai", "gpt-4o", 2.5, "2025-01-01T00:00:00Z", tsPtr("2026-12-01T00:00:00Z")),
			},
			provider:  "openai",
			model:     "gpt-4o",
			at:        ts("2026-12-01T00:00:00Z"),
			wantModel: "gpt-4o",
			wantInput: 3.0,
		},
		{
			name:      "P5 lookup is case-insensitive",
			rows:      []*models.LLMModel{priceRow("openai", "gpt-4o", 2.5, "2025-01-01T00:00:00Z", nil)},
			provider:  "OpenAI",
			model:     "GPT-4O",
			at:        at,
			wantModel: "gpt-4o",
		},
		{
			name:     "P6 provider must match",
			rows:     []*models.LLMModel{priceRow("openai", "gpt-4o", 2.5, "2025-01-01T00:00:00Z", nil)},
			provider: "azure",
			model:    "gpt-4o",
			at:       at,
		},
		{
			name:     "event before first version is unpriced",
			rows:     []*models.LLMModel{priceRow("openai", "gpt-4o", 2.5, "2025-01-01T00:00:00Z", nil)},
			provider: "openai",
			model:    "gpt-4o",
			at:       ts("2024-06-01T00:00:00Z"),
		},
		{
			name:      "exact match beats prefix",
			rows:      []*models.LLMModel{priceRow("openai", "gpt-4o", 2.5, "2025-01-01T00:00:00Z", nil), priceRow("openai", "gpt-4o-audio-preview", 40, "2025-01-01T00:00:00Z", nil)},
			provider:  "openai",
			model:     "gpt-4o-audio-preview",
			at:        at,
			wantModel: "gpt-4o-audio-preview",
			wantInput: 40,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewPricingService(&fakeModelLister{rows: tt.rows})
			got, err := svc.Resolve(context.Background(), tt.provider, tt.model, tt.at)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantModel == "" {
				if got != nil {
					t.Fatalf("want nil, got %s", got.Model)
				}
				return
			}
			if got == nil {
				t.Fatalf("want %s, got nil", tt.wantModel)
			}
			if got.Model != tt.wantModel {
				t.Fatalf("got model %s, want %s", got.Model, tt.wantModel)
			}
			if tt.wantInput != 0 && got.InputCostPer1M != tt.wantInput {
				t.Fatalf("got input price %v, want %v", got.InputCostPer1M, tt.wantInput)
			}
		})
	}
}

func TestPricingServiceCaching(t *testing.T) {
	repo := &fakeModelLister{rows: []*models.LLMModel{priceRow("openai", "gpt-4o", 2.5, "2025-01-01T00:00:00Z", nil)}}
	now := ts("2026-11-21T10:00:00Z")
	svc := &pricingService{repo: repo, ttl: pricingCacheTTL, now: func() time.Time { return now }}
	ctx := context.Background()
	at := ts("2026-11-21T09:00:00Z")

	if _, err := svc.Resolve(ctx, "openai", "gpt-4o", at); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Resolve(ctx, "openai", "gpt-4o", at); err != nil {
		t.Fatal(err)
	}
	if repo.calls != 1 {
		t.Fatalf("want 1 load within TTL, got %d", repo.calls)
	}

	svc.Invalidate()
	if _, err := svc.Resolve(ctx, "openai", "gpt-4o", at); err != nil {
		t.Fatal(err)
	}
	if repo.calls != 2 {
		t.Fatalf("want reload after Invalidate, got %d loads", repo.calls)
	}

	now = now.Add(61 * time.Second)
	repo.err = errors.New("db down")
	got, err := svc.Resolve(ctx, "openai", "gpt-4o", at)
	if err != nil {
		t.Fatalf("refresh failure with a snapshot should not error: %v", err)
	}
	if got == nil || got.Model != "gpt-4o" {
		t.Fatalf("want previous snapshot to be used, got %v", got)
	}
	if repo.calls != 3 {
		t.Fatalf("want reload attempt after TTL, got %d loads", repo.calls)
	}
}

func TestPricingServiceInitialLoadFailure(t *testing.T) {
	svc := NewPricingService(&fakeModelLister{err: errors.New("db down")})
	if _, err := svc.Resolve(context.Background(), "openai", "gpt-4o", time.Now()); err == nil {
		t.Fatal("want error when no snapshot exists")
	}
}
