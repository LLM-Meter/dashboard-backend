package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

var (
	errConcurrentVersion = apperr.Conflict("a price version for this model with the same effective_from already exists or was created concurrently")
	errNoCurrentVersion  = apperr.NotFound("No current price version for this provider and model")
)

// LLMModelAdminService manages price versions. Every write invalidates the pricing cache
// so new events are priced with the change immediately.
type LLMModelAdminService interface {
	List(ctx context.Context, includeHistory bool) ([]*models.LLMModel, error)
	CreateVersion(ctx context.Context, m *models.LLMModel) (*models.LLMModel, error)
	PatchCurrent(ctx context.Context, provider, model string, patch repository.LLMModelPatch) (*models.LLMModel, error)
}

type llmModelAdminService struct {
	repo    repository.LLMModelRepository
	pricing PricingService
}

func NewLLMModelAdminService(repo repository.LLMModelRepository, pricing PricingService) LLMModelAdminService {
	return &llmModelAdminService{repo: repo, pricing: pricing}
}

func (s *llmModelAdminService) List(ctx context.Context, includeHistory bool) ([]*models.LLMModel, error) {
	if includeHistory {
		return s.repo.ListAll(ctx)
	}
	return s.repo.ListCurrent(ctx)
}

func (s *llmModelAdminService) CreateVersion(ctx context.Context, m *models.LLMModel) (*models.LLMModel, error) {
	created, err := s.repo.CreateVersion(ctx, m)
	var versionErr *repository.VersionConflictError
	switch {
	case errors.As(err, &versionErr):
		return nil, apperr.Conflict(fmt.Sprintf(
			"effective_from must be after the current version's effective_from (%s)",
			versionErr.CurrentEffectiveFrom.UTC().Format(time.RFC3339))).Wrap(err)
	case errors.Is(err, repository.ErrConflict):
		return nil, errConcurrentVersion.Wrap(err)
	case err != nil:
		return nil, err
	}
	s.pricing.Invalidate()
	return created, nil
}

func (s *llmModelAdminService) PatchCurrent(ctx context.Context, provider, model string, patch repository.LLMModelPatch) (*models.LLMModel, error) {
	updated, err := s.repo.PatchCurrent(ctx, provider, model, patch)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, errNoCurrentVersion
	}
	if err != nil {
		return nil, err
	}
	s.pricing.Invalidate()
	return updated, nil
}
