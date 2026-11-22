package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/pricing"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

type UsageEventService interface {
	// CreateEvent returns an apperr validation error when the event is invalid.
	CreateEvent(ctx context.Context, customerID int64, req *dtos.CreateUsageEventRequest) (*dtos.UsageEventResult, error)
	CreateEvents(ctx context.Context, customerID int64, raw []json.RawMessage) (*dtos.UsageEventBatchResponse, error)
}

type usageEventService struct {
	repo           repository.UsageEventRepository
	aggregatorRepo repository.AggregatorRepository
	pricing        PricingService
	now            func() time.Time
}

func NewUsageEventService(
	repo repository.UsageEventRepository,
	aggregatorRepo repository.AggregatorRepository,
	pricing PricingService,
) UsageEventService {
	return &usageEventService{
		repo:           repo,
		aggregatorRepo: aggregatorRepo,
		pricing:        pricing,
		now:            time.Now,
	}
}

func (s *usageEventService) CreateEvent(ctx context.Context, customerID int64, req *dtos.CreateUsageEventRequest) (*dtos.UsageEventResult, error) {
	v, errs := validateUsageEvent(req, s.now())
	if len(errs) > 0 {
		return nil, apperr.Validation(errs)
	}

	results, err := s.store(ctx, customerID, []*validatedEvent{v})
	if err != nil {
		return nil, err
	}
	return &results[0], nil
}

func (s *usageEventService) CreateEvents(ctx context.Context, customerID int64, raw []json.RawMessage) (*dtos.UsageEventBatchResponse, error) {
	now := s.now()
	resp := &dtos.UsageEventBatchResponse{Results: make([]dtos.UsageEventResult, len(raw))}

	var valid []*validatedEvent
	var validIndexes []int
	for i, item := range raw {
		index := i
		var req dtos.CreateUsageEventRequest
		if err := json.Unmarshal(item, &req); err != nil {
			resp.Results[i] = rejectedResult(&index, nil, []FieldError{decodeErrorToFieldError(err)})
			continue
		}
		v, errs := validateUsageEvent(&req, now)
		if len(errs) > 0 {
			resp.Results[i] = rejectedResult(&index, req.EventID, errs)
			continue
		}
		valid = append(valid, v)
		validIndexes = append(validIndexes, i)
	}

	stored, err := s.store(ctx, customerID, valid)
	if err != nil {
		return nil, err
	}
	for j, i := range validIndexes {
		index := i
		stored[j].Index = &index
		resp.Results[i] = stored[j]
	}

	for _, r := range resp.Results {
		switch r.Status {
		case dtos.UsageEventStatusAccepted:
			resp.Accepted++
		case dtos.UsageEventStatusDuplicate:
			resp.Duplicates++
		case dtos.UsageEventStatusRejected:
			resp.Rejected++
		}
	}
	return resp, nil
}

func rejectedResult(index *int, eventID *string, errs []FieldError) dtos.UsageEventResult {
	return dtos.UsageEventResult{Index: index, EventID: eventID, Status: dtos.UsageEventStatusRejected, Errors: errs}
}

// store prices, registers aggregators for and inserts validated events.
// Results are in input order.
func (s *usageEventService) store(ctx context.Context, customerID int64, events []*validatedEvent) ([]dtos.UsageEventResult, error) {
	if len(events) == 0 {
		return nil, nil
	}

	pending := make([]*models.UsageEvent, len(events))
	for i, v := range events {
		p, err := s.price(ctx, customerID, v)
		if err != nil {
			return nil, err
		}
		pending[i] = p
	}

	if err := s.registerAggregators(ctx, customerID, events); err != nil {
		return nil, err
	}

	// Rows sharing (event_id, timestamp) within one request collapse onto the first.
	firstByKey := make(map[string]int)
	sourceOf := make([]int, len(pending))
	var unique []*models.UsageEvent
	var uniqueOf []int
	for i, p := range pending {
		key := p.EventID + "|" + p.Timestamp.Format(time.RFC3339Nano)
		if first, ok := firstByKey[key]; ok {
			sourceOf[i] = first
			continue
		}
		firstByKey[key] = i
		sourceOf[i] = i
		uniqueOf = append(uniqueOf, i)
		unique = append(unique, p)
	}

	inserted, err := s.repo.InsertMany(ctx, unique)
	if err != nil {
		return nil, fmt.Errorf("failed to insert usage events: %w", err)
	}
	if len(inserted) != len(unique) {
		return nil, fmt.Errorf("insert returned %d results for %d events", len(inserted), len(unique))
	}
	byPending := make(map[int]repository.InsertResult, len(unique))
	for j, i := range uniqueOf {
		byPending[i] = inserted[j]
	}

	results := make([]dtos.UsageEventResult, len(pending))
	for i, p := range pending {
		res := byPending[sourceOf[i]]
		status := dtos.UsageEventStatusAccepted
		if sourceOf[i] != i || !res.Inserted {
			status = dtos.UsageEventStatusDuplicate
		}
		eventID := p.EventID
		cost := res.Cost
		costSource := res.CostSource
		results[i] = dtos.UsageEventResult{
			EventID:     &eventID,
			Status:      status,
			Cost:        &cost,
			CostSource:  &costSource,
			PricedModel: res.PricedModel,
		}
	}
	return results, nil
}

func (s *usageEventService) price(ctx context.Context, customerID int64, v *validatedEvent) (*models.UsageEvent, error) {
	price, err := s.pricing.Resolve(ctx, v.Provider, v.Model, v.Timestamp)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve price: %w", err)
	}

	var pricedModel *string
	if price != nil {
		m := price.Model
		pricedModel = &m
	}

	var cost float64
	var costSource string
	switch {
	case v.ClientCost != nil:
		cost = *v.ClientCost
		costSource = models.CostSourceClient
	case price == nil:
		costSource = models.CostSourceUnpriced
	default:
		cost = pricing.ComputeCost(v.Usage, price, v.ServiceTier)
		costSource = models.CostSourceComputed
	}

	aggregators := make(map[string]string, len(v.Aggregators)+2)
	for key, agg := range v.Aggregators {
		aggregators[key] = agg.Value
	}
	aggregators[string(models.AggregatorTypeProvider)] = v.Provider
	if pricedModel != nil {
		aggregators[string(models.AggregatorTypeModel)] = *pricedModel
	} else {
		aggregators[string(models.AggregatorTypeModel)] = strings.ToLower(v.Model)
	}

	provider := v.Provider
	return &models.UsageEvent{
		EventID:            v.EventID,
		Timestamp:          v.Timestamp,
		Model:              v.Model,
		PricedModel:        pricedModel,
		ProviderID:         &provider,
		CustomerID:         customerID,
		InputTokens:        v.Usage.InputTokens,
		CachedInputTokens:  v.Usage.CachedInputTokens,
		CacheWriteTokens:   v.Usage.CacheWriteTokens,
		CacheWrite1hTokens: v.Usage.CacheWrite1hTokens,
		OutputTokens:       v.Usage.OutputTokens,
		ReasoningTokens:    v.Usage.ReasoningTokens,
		ServiceTier:        v.ServiceTier,
		Cost:               cost,
		CostSource:         costSource,
		Currency:           "USD",
		Aggregators:        aggregators,
	}, nil
}

// registerAggregators creates the aggregator rows for every key used by events, once per request.
// When a key appears with different metric_types, the first occurrence wins.
func (s *usageEventService) registerAggregators(ctx context.Context, customerID int64, events []*validatedEvent) error {
	metricTypes := make(map[string]*string)
	for _, v := range events {
		keys := make([]string, 0, len(v.Aggregators))
		for key := range v.Aggregators {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if _, seen := metricTypes[key]; !seen {
				metricTypes[key] = v.Aggregators[key].MetricType
			}
		}
	}

	keys := make([]string, 0, len(metricTypes))
	for key := range metricTypes {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	aggregators := make([]*models.Aggregator, 0, len(keys)+2)
	for _, key := range keys {
		aggregators = append(aggregators, &models.Aggregator{
			Name:       key,
			Type:       models.AggregatorTypeMetric,
			CustomerID: &customerID,
			MetricType: metricTypes[key],
		})
	}
	for _, t := range []models.AggregatorType{models.AggregatorTypeModel, models.AggregatorTypeProvider} {
		metricType := string(t)
		aggregators = append(aggregators, &models.Aggregator{
			Name:       string(t),
			Type:       t,
			CustomerID: &customerID,
			MetricType: &metricType,
		})
	}

	if err := s.aggregatorRepo.CreateBulk(ctx, aggregators); err != nil {
		return fmt.Errorf("failed to create aggregators: %w", err)
	}
	return nil
}
