package service

import (
	"context"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

type UsageEventService interface {
	CreateEvent(ctx context.Context, event *models.UsageEvent) error
}

type usageEventService struct {
	repo repository.UsageEventRepository
}

func NewUsageEventService(repo repository.UsageEventRepository) UsageEventService {
	return &usageEventService{repo: repo}
}

func (s *usageEventService) CreateEvent(ctx context.Context, event *models.UsageEvent) error {
	return s.repo.Create(ctx, event)
}

