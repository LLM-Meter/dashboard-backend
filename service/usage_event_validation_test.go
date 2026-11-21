package service

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/pricing"
)

var validationNow = time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC)

func strPtr(s string) *string        { return &s }
func floatPtr(f float64) *float64    { return &f }
func timePtr(t time.Time) *time.Time { return &t }

func validRequest() *dtos.CreateUsageEventRequest {
	return &dtos.CreateUsageEventRequest{
		EventID:  strPtr("evt_1"),
		Provider: "openai",
		Model:    "gpt-4o",
		Usage:    json.RawMessage(`{"prompt_tokens": 100, "completion_tokens": 10}`),
	}
}

func hasFieldError(errs []FieldError, field string) bool {
	for _, e := range errs {
		if e.Field == field {
			return true
		}
	}
	return false
}

func TestValidateUsageEventRejections(t *testing.T) {
	tooMany := map[string]dtos.Aggregator{}
	for i := 0; i < 21; i++ {
		tooMany[fmt.Sprintf("key_%d", i)] = dtos.Aggregator{Value: "v"}
	}

	tests := []struct {
		name   string
		mutate func(r *dtos.CreateUsageEventRequest)
		field  string
	}{
		{"reserved aggregator key model", func(r *dtos.CreateUsageEventRequest) {
			r.Aggregators = map[string]dtos.Aggregator{"model": {Value: "x"}}
		}, "aggregators.model"},
		{"reserved aggregator key provider", func(r *dtos.CreateUsageEventRequest) {
			r.Aggregators = map[string]dtos.Aggregator{"provider": {Value: "x"}}
		}, "aggregators.provider"},
		{"21 aggregators", func(r *dtos.CreateUsageEventRequest) { r.Aggregators = tooMany }, "aggregators"},
		{"invalid aggregator key", func(r *dtos.CreateUsageEventRequest) {
			r.Aggregators = map[string]dtos.Aggregator{"Team-Name": {Value: "x"}}
		}, "aggregators.Team-Name"},
		{"empty aggregator value", func(r *dtos.CreateUsageEventRequest) {
			r.Aggregators = map[string]dtos.Aggregator{"team": {Value: ""}}
		}, "aggregators.team.value"},
		{"timestamp 10 minutes in the future", func(r *dtos.CreateUsageEventRequest) {
			r.Timestamp = timePtr(validationNow.Add(10 * time.Minute))
		}, "timestamp"},
		{"timestamp 31 days old", func(r *dtos.CreateUsageEventRequest) {
			r.Timestamp = timePtr(validationNow.Add(-31 * 24 * time.Hour))
		}, "timestamp"},
		{"missing usage", func(r *dtos.CreateUsageEventRequest) { r.Usage = nil }, "usage"},
		{"null usage", func(r *dtos.CreateUsageEventRequest) { r.Usage = json.RawMessage(`null`) }, "usage"},
		{"negative cost", func(r *dtos.CreateUsageEventRequest) { r.Cost = floatPtr(-1) }, "cost"},
		{"missing provider", func(r *dtos.CreateUsageEventRequest) { r.Provider = "  " }, "provider"},
		{"missing model", func(r *dtos.CreateUsageEventRequest) { r.Model = "" }, "model"},
		{"model too long", func(r *dtos.CreateUsageEventRequest) { r.Model = strings.Repeat("m", 129) }, "model"},
		{"event_id bad characters", func(r *dtos.CreateUsageEventRequest) { r.EventID = strPtr("evt 1") }, "event_id"},
		{"event_id empty", func(r *dtos.CreateUsageEventRequest) { r.EventID = strPtr("") }, "event_id"},
		{"unknown usage_format", func(r *dtos.CreateUsageEventRequest) { r.UsageFormat = strPtr("bedrock") }, "usage_format"},
		{"cached exceeds prompt", func(r *dtos.CreateUsageEventRequest) {
			r.Usage = json.RawMessage(`{"prompt_tokens": 100, "prompt_tokens_details": {"cached_tokens": 200}}`)
		}, "usage"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := validRequest()
			tt.mutate(req)
			v, errs := validateUsageEvent(req, validationNow)
			if v != nil {
				t.Fatalf("expected rejection, got %+v", v)
			}
			if !hasFieldError(errs, tt.field) {
				t.Fatalf("expected error on %q, got %+v", tt.field, errs)
			}
		})
	}
}

func TestValidateUsageEventAccepts(t *testing.T) {
	t.Run("zero output tokens (embeddings)", func(t *testing.T) {
		req := validRequest()
		req.Model = "text-embedding-3-small"
		req.Usage = json.RawMessage(`{"prompt_tokens": 8, "completion_tokens": 0, "total_tokens": 8}`)
		v, errs := validateUsageEvent(req, validationNow)
		if len(errs) > 0 {
			t.Fatalf("unexpected errors: %+v", errs)
		}
		if v.Usage.InputTokens != 8 || v.Usage.OutputTokens != 0 {
			t.Fatalf("unexpected usage %+v", v.Usage)
		}
	})

	t.Run("defaults and normalization", func(t *testing.T) {
		req := &dtos.CreateUsageEventRequest{
			ProviderID: " OpenAI ",
			Model:      " gpt-4o-2024-08-06 ",
			Usage:      json.RawMessage(`{"input_tokens": 10, "output_tokens": 2}`),
			Cost:       floatPtr(0.0000015),
		}
		v, errs := validateUsageEvent(req, validationNow)
		if len(errs) > 0 {
			t.Fatalf("unexpected errors: %+v", errs)
		}
		if v.Provider != "openai" {
			t.Errorf("provider = %q, want openai (from deprecated provider_id)", v.Provider)
		}
		if v.Model != "gpt-4o-2024-08-06" {
			t.Errorf("model = %q, want trimmed with case preserved", v.Model)
		}
		if !v.Timestamp.Equal(validationNow) {
			t.Errorf("timestamp = %v, want now", v.Timestamp)
		}
		if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(v.EventID) {
			t.Errorf("event_id = %q, want generated UUIDv4", v.EventID)
		}
		if v.ServiceTier != pricing.TierStandard {
			t.Errorf("service tier = %q, want standard", v.ServiceTier)
		}
		if v.ClientCost == nil || *v.ClientCost != 0.000002 {
			t.Errorf("client cost = %v, want rounded half-up to 0.000002", v.ClientCost)
		}
		if v.Usage.InputTokens != 10 {
			t.Errorf("openai input_tokens should detect responses format, got %+v", v.Usage)
		}
	})

	t.Run("anthropic usage service_tier used when top-level absent", func(t *testing.T) {
		req := validRequest()
		req.Provider = "anthropic"
		req.Model = "claude-sonnet-4-5"
		req.Usage = json.RawMessage(`{"input_tokens": 1, "output_tokens": 1, "service_tier": "batch"}`)
		v, errs := validateUsageEvent(req, validationNow)
		if len(errs) > 0 {
			t.Fatalf("unexpected errors: %+v", errs)
		}
		if v.ServiceTier != pricing.TierBatch {
			t.Fatalf("service tier = %q, want batch", v.ServiceTier)
		}

		req.ServiceTier = strPtr("standard")
		v, _ = validateUsageEvent(req, validationNow)
		if v.ServiceTier != pricing.TierStandard {
			t.Fatalf("top-level service_tier must win, got %q", v.ServiceTier)
		}
	})

	t.Run("unknown service_tier falls back to standard", func(t *testing.T) {
		req := validRequest()
		req.ServiceTier = strPtr("scale")
		v, errs := validateUsageEvent(req, validationNow)
		if len(errs) > 0 {
			t.Fatalf("unexpected errors: %+v", errs)
		}
		if v.ServiceTier != pricing.TierStandard {
			t.Fatalf("service tier = %q, want standard", v.ServiceTier)
		}
	})

	t.Run("timestamp edges", func(t *testing.T) {
		for _, ts := range []time.Time{
			validationNow.Add(5 * time.Minute),
			validationNow.Add(-30 * 24 * time.Hour),
		} {
			req := validRequest()
			req.Timestamp = timePtr(ts)
			if _, errs := validateUsageEvent(req, validationNow); len(errs) > 0 {
				t.Errorf("timestamp %v: unexpected errors %+v", ts, errs)
			}
		}
	})

	t.Run("20 aggregators", func(t *testing.T) {
		req := validRequest()
		req.Aggregators = map[string]dtos.Aggregator{}
		for i := 0; i < 20; i++ {
			req.Aggregators[fmt.Sprintf("key_%d", i)] = dtos.Aggregator{Value: "v"}
		}
		if _, errs := validateUsageEvent(req, validationNow); len(errs) > 0 {
			t.Fatalf("unexpected errors: %+v", errs)
		}
	})
}
