package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/LLM-Meter/dashboard-backend/models"
)

type PricingService interface {
	// Resolve returns the price row valid for (provider, model) at time `at`, or nil if none.
	Resolve(ctx context.Context, provider, model string, at time.Time) (*models.LLMModel, error)
	Invalidate()
}

// LLMModelLister is the subset of repository.LLMModelRepository the pricing cache needs.
type LLMModelLister interface {
	ListAll(ctx context.Context) ([]*models.LLMModel, error)
}

const pricingCacheTTL = 60 * time.Second

// pricingService keeps the whole llm_model table in memory and refreshes it lazily.
//
// Lookup is an exact model match first, then the longest stored model that is a
// "-"-delimited prefix of the requested model (so dated snapshots like
// gpt-4o-2024-08-06 price as gpt-4o). Known limitation: prefix matching can
// mis-price variants such as gpt-4o-audio-preview (priced as gpt-4o); fix by adding
// an exact row for the variant via the admin API.
type pricingService struct {
	repo LLMModelLister
	ttl  time.Duration
	now  func() time.Time

	mu         sync.RWMutex
	byProvider map[string][]*models.LLMModel
	loaded     bool
	loadedAt   time.Time
}

func NewPricingService(repo LLMModelLister) PricingService {
	return &pricingService{
		repo: repo,
		ttl:  pricingCacheTTL,
		now:  time.Now,
	}
}

func (s *pricingService) Invalidate() {
	s.mu.Lock()
	s.loadedAt = time.Time{}
	s.mu.Unlock()
}

func (s *pricingService) Resolve(ctx context.Context, provider, model string, at time.Time) (*models.LLMModel, error) {
	index, err := s.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return resolvePrice(index, strings.ToLower(strings.TrimSpace(provider)), strings.ToLower(strings.TrimSpace(model)), at), nil
}

func (s *pricingService) isFresh() bool {
	return s.loaded && s.now().Sub(s.loadedAt) < s.ttl
}

func (s *pricingService) snapshot(ctx context.Context) (map[string][]*models.LLMModel, error) {
	s.mu.RLock()
	if s.isFresh() {
		index := s.byProvider
		s.mu.RUnlock()
		return index, nil
	}
	s.mu.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isFresh() {
		return s.byProvider, nil
	}

	rows, err := s.repo.ListAll(ctx)
	if err != nil {
		if s.loaded {
			slog.WarnContext(ctx, "pricing refresh failed, using previous snapshot", "error", err)
			s.loadedAt = s.now()
			return s.byProvider, nil
		}
		return nil, fmt.Errorf("failed to load pricing: %w", err)
	}

	index := make(map[string][]*models.LLMModel)
	for _, row := range rows {
		m := *row
		m.Provider = strings.ToLower(m.Provider)
		m.Model = strings.ToLower(m.Model)
		index[m.Provider] = append(index[m.Provider], &m)
	}
	s.byProvider = index
	s.loaded = true
	s.loadedAt = s.now()
	return index, nil
}

// resolvePrice expects provider and model to be lower-cased.
func resolvePrice(index map[string][]*models.LLMModel, provider, model string, at time.Time) *models.LLMModel {
	rows := index[provider]

	group := model
	hasExact := false
	for _, row := range rows {
		if row.Model == model {
			hasExact = true
			break
		}
	}
	if !hasExact {
		group = ""
		for _, row := range rows {
			if len(row.Model) > len(group) && strings.HasPrefix(model, row.Model+"-") {
				group = row.Model
			}
		}
		if group == "" {
			return nil
		}
	}

	for _, row := range rows {
		if row.Model != group {
			continue
		}
		if !at.Before(row.EffectiveFrom) && (row.EffectiveTo == nil || at.Before(*row.EffectiveTo)) {
			m := *row
			return &m
		}
	}
	return nil
}
