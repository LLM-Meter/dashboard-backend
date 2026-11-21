package service

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/pricing"
)

type FieldError = dtos.FieldError

const (
	maxEventIDLength       = 128
	maxProviderLength      = 64
	maxModelLength         = 128
	maxAggregators         = 20
	maxAggregatorValue     = 256
	maxAggregatorMetric    = 100
	maxEventAge            = 30 * 24 * time.Hour
	maxEventFutureSkew     = 5 * time.Minute
	reservedModelKey       = "model"
	reservedProviderKey    = "provider"
	usageServiceTierKey    = "service_tier"
	fieldAggregatorsPrefix = "aggregators"
)

var (
	eventIDPattern       = regexp.MustCompile(`^[A-Za-z0-9_\-:.]+$`)
	aggregatorKeyPattern = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)
)

// validatedEvent is a request that passed validation, with usage already normalized.
type validatedEvent struct {
	EventID     string
	Timestamp   time.Time
	Provider    string
	Model       string
	Usage       pricing.NormalizedUsage
	ServiceTier string
	ClientCost  *float64
	Aggregators map[string]dtos.Aggregator
}

// validateUsageEvent applies the request rules and normalizes usage. All violations are returned.
func validateUsageEvent(req *dtos.CreateUsageEventRequest, now time.Time) (*validatedEvent, []FieldError) {
	var errs []FieldError
	addErr := func(field, format string, args ...any) {
		errs = append(errs, FieldError{Field: field, Message: fmt.Sprintf(format, args...)})
	}
	v := &validatedEvent{}

	if req.EventID != nil {
		id := *req.EventID
		switch {
		case id == "" || len(id) > maxEventIDLength:
			addErr("event_id", "event_id must be between 1 and %d characters", maxEventIDLength)
		case !eventIDPattern.MatchString(id):
			addErr("event_id", "event_id may only contain letters, digits, '_', '-', ':' and '.'")
		default:
			v.EventID = id
		}
	} else {
		v.EventID = newUUIDv4()
	}

	now = now.UTC()
	if req.Timestamp != nil {
		t := req.Timestamp.UTC().Truncate(time.Microsecond)
		switch {
		case t.Before(now.Add(-maxEventAge)):
			addErr("timestamp", "timestamp must be within the last 30 days")
		case t.After(now.Add(maxEventFutureSkew)):
			addErr("timestamp", "timestamp must not be more than 5 minutes in the future")
		default:
			v.Timestamp = t
		}
	} else {
		v.Timestamp = now.Truncate(time.Microsecond)
	}

	provider := strings.TrimSpace(req.Provider)
	if provider == "" {
		provider = strings.TrimSpace(req.ProviderID)
	}
	provider = strings.ToLower(provider)
	switch n := utf8.RuneCountInString(provider); {
	case n == 0:
		addErr("provider", "provider is required")
	case n > maxProviderLength:
		addErr("provider", "provider must be at most %d characters", maxProviderLength)
	default:
		v.Provider = provider
	}

	model := strings.TrimSpace(req.Model)
	switch n := utf8.RuneCountInString(model); {
	case n == 0:
		addErr("model", "model is required")
	case n > maxModelLength:
		addErr("model", "model must be at most %d characters", maxModelLength)
	default:
		v.Model = model
	}

	format := ""
	if req.UsageFormat != nil {
		format = strings.ToLower(strings.TrimSpace(*req.UsageFormat))
		if !pricing.IsValidFormat(format) {
			addErr("usage_format", "usage_format must be one of: openai_chat, openai_responses, anthropic, gemini, normalized")
			format = ""
		}
	}

	usage, err := pricing.ParseUsage(req.Usage)
	if err != nil {
		addErr("usage", "%s", err.Error())
	} else if req.UsageFormat == nil || format != "" {
		if format == "" {
			format = pricing.DetectFormat(v.Provider, usage)
		}
		normalized, err := pricing.Normalize(format, usage)
		if err != nil {
			var ue *pricing.UsageError
			if !errors.As(err, &ue) {
				addErr("usage", "usage is invalid")
			} else {
				addErr("usage", "%s", ue.Message)
			}
		} else {
			v.Usage = normalized
		}
	}

	switch {
	case req.ServiceTier != nil:
		v.ServiceTier = pricing.NormalizeTier(*req.ServiceTier)
	case format == pricing.FormatAnthropic:
		v.ServiceTier = pricing.NormalizeTier(usageString(usage, usageServiceTierKey))
	default:
		v.ServiceTier = pricing.TierStandard
	}

	if req.Cost != nil {
		if *req.Cost < 0 {
			addErr("cost", "cost must be greater than or equal to 0")
		} else {
			c := pricing.Round6(*req.Cost)
			v.ClientCost = &c
		}
	}

	if len(req.Aggregators) > maxAggregators {
		addErr(fieldAggregatorsPrefix, "at most %d aggregators are allowed", maxAggregators)
	} else {
		keys := make([]string, 0, len(req.Aggregators))
		for k := range req.Aggregators {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, key := range keys {
			agg := req.Aggregators[key]
			field := fieldAggregatorsPrefix + "." + key
			switch {
			case key == reservedModelKey || key == reservedProviderKey:
				addErr(field, "aggregator key %q is reserved", key)
				continue
			case !aggregatorKeyPattern.MatchString(key):
				addErr(field, "aggregator key must match ^[a-z0-9_]{1,64}$")
				continue
			}
			if n := utf8.RuneCountInString(agg.Value); n == 0 || n > maxAggregatorValue {
				addErr(field+".value", "value must be between 1 and %d characters", maxAggregatorValue)
			}
			if agg.MetricType != nil && utf8.RuneCountInString(*agg.MetricType) > maxAggregatorMetric {
				addErr(field+".metric_type", "metric_type must be at most %d characters", maxAggregatorMetric)
			}
		}
		v.Aggregators = req.Aggregators
	}

	if len(errs) > 0 {
		return nil, errs
	}
	if v.Aggregators == nil {
		v.Aggregators = map[string]dtos.Aggregator{}
	}
	return v, nil
}

func usageString(usage map[string]json.RawMessage, key string) string {
	raw, ok := usage[key]
	if !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s
}

// decodeErrorToFieldError turns a json.Unmarshal error on one event into a client-facing error.
func decodeErrorToFieldError(err error) FieldError {
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) && typeErr.Field != "" {
		return FieldError{Field: typeErr.Field, Message: fmt.Sprintf("%s has an invalid type", typeErr.Field)}
	}
	var timeErr *time.ParseError
	if errors.As(err, &timeErr) {
		return FieldError{Field: "timestamp", Message: "timestamp must be an RFC3339 timestamp"}
	}
	return FieldError{Field: "event", Message: "event must be a valid JSON object"}
}

func newUUIDv4() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("crypto/rand failed: %v", err))
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
