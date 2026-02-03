package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

type CustomerService interface {
	Register(ctx context.Context, customer *models.Customer) (*models.CustomerWithAPIKey, error)
	GetByID(ctx context.Context, id int64) (*models.CustomerResponse, error)
	RegenerateAPIKey(ctx context.Context, id int64) (string, error)
	Update(ctx context.Context, customer *models.Customer) error
}

type customerService struct {
	customerRepo             repository.CustomerRepository
	aggregationWatermarkRepo repository.AggregationWatermarkRepository
}

func NewCustomerService(
	customerRepo repository.CustomerRepository,
	aggregationWatermarkRepo repository.AggregationWatermarkRepository,
) CustomerService {
	return &customerService{
		customerRepo:             customerRepo,
		aggregationWatermarkRepo: aggregationWatermarkRepo,
	}
}

func (s *customerService) Register(ctx context.Context, customer *models.Customer) (*models.CustomerWithAPIKey, error) {
	existingCustomer, err := s.customerRepo.FindByEmail(ctx, customer.Email)
	if err == nil && existingCustomer != nil {
		return nil, fmt.Errorf("customer with email %s already exists", customer.Email)
	}

	apiKey, err := generateAPIKey()
	if err != nil {
		return nil, fmt.Errorf("failed to generate API key: %w", err)
	}

	customer.IsActive = true
	err = s.customerRepo.Create(ctx, customer, apiKey)
	if err != nil {
		return nil, fmt.Errorf("failed to register customer: %w", err)
	}

	watermark := &models.AggregationWatermark{
		AggregationName:             "daily_cost_aggregations",
		CustomerID:                  customer.ID,
		LastProcessedEventTimestamp: nil,
	}
	err = s.aggregationWatermarkRepo.Create(ctx, watermark)
	if err != nil {
		return nil, fmt.Errorf("failed to create aggregation watermark: %w", err)
	}

	return &models.CustomerWithAPIKey{
		Customer: *customer,
		APIKey:   apiKey,
	}, nil
}

func (s *customerService) GetByID(ctx context.Context, id int64) (*models.CustomerResponse, error) {
	customer, err := s.customerRepo.FindByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to get customer: %w", err)
	}

	response := &models.CustomerResponse{
		ID:        customer.ID,
		Name:      customer.Name,
		Email:     customer.Email,
		Phone:     customer.Phone,
		Address:   customer.Address,
		City:      customer.City,
		State:     customer.State,
		Zip:       customer.Zip,
		Country:   customer.Country,
		IsActive:  customer.IsActive,
		CreatedAt: customer.CreatedAt,
		UpdatedAt: customer.UpdatedAt,
	}

	if customer.LastUsedAt.Valid {
		response.LastUsedAt = &customer.LastUsedAt.Time
	}

	return response, nil
}

func (s *customerService) RegenerateAPIKey(ctx context.Context, id int64) (string, error) {
	_, err := s.customerRepo.FindByID(ctx, id)
	if err != nil {
		return "", fmt.Errorf("customer not found: %w", err)
	}

	newAPIKey, err := generateAPIKey()
	if err != nil {
		return "", fmt.Errorf("failed to generate API key: %w", err)
	}

	err = s.customerRepo.RegenerateAPIKey(ctx, id, newAPIKey)
	if err != nil {
		return "", fmt.Errorf("failed to regenerate API key: %w", err)
	}

	return newAPIKey, nil
}

func (s *customerService) Update(ctx context.Context, customer *models.Customer) error {
	_, err := s.customerRepo.FindByID(ctx, customer.ID)
	if err != nil {
		return fmt.Errorf("customer not found: %w", err)
	}

	err = s.customerRepo.Update(ctx, customer)
	if err != nil {
		return fmt.Errorf("failed to update customer: %w", err)
	}

	return nil
}

func generateAPIKey() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}

	apiKey := "llm_" + base64.URLEncoding.EncodeToString(bytes)
	return apiKey, nil
}
