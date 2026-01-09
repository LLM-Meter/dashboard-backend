package service

import (
	"context"
	"fmt"
	"time"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

type DashboardService interface {
	GetTopCostsByAggregator(ctx context.Context, customerID int64, aggregatorName string, startDate, endDate time.Time, limit int) ([]models.DailyCostAggregation, error)
}

type dashboardService struct {
	repo repository.DashboardRepository
}

func NewDashboardService(repo repository.DashboardRepository) DashboardService {
	return &dashboardService{repo: repo}
}

func (s *dashboardService) GetTopCostsByAggregator(ctx context.Context, customerID int64, aggregatorName string, startDate, endDate time.Time, limit int) ([]models.DailyCostAggregation, error) {
	if customerID == 0 {
		return nil, fmt.Errorf("customer_id is required")
	}
	if aggregatorName == "" {
		return nil, fmt.Errorf("aggregator_name is required")
	}
	if limit <= 0 || limit > 100 {
		limit = 5
	}
	
	if startDate.IsZero() {
		startDate = time.Now().AddDate(0, 0, -30)
	}
	if endDate.IsZero() {
		endDate = time.Now()
	}
	
	return s.repo.GetTopCostsByAggregator(ctx, customerID, aggregatorName, startDate, endDate, limit)
}

