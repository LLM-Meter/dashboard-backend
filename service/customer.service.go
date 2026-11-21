package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

// ErrEmailTaken is returned by Register when an account with the email already exists.
var ErrEmailTaken = errors.New("an account with this email already exists")

type CustomerService interface {
	Register(ctx context.Context, customer *models.Customer) (*models.CustomerWithAPIKey, error)
	GetByID(ctx context.Context, id int64) (*models.CustomerResponse, error)
	RegenerateAPIKey(ctx context.Context, id int64) (string, error)
	Update(ctx context.Context, customer *models.Customer) error
}

type customerService struct {
	customerRepo repository.CustomerRepository
}

func NewCustomerService(customerRepo repository.CustomerRepository) CustomerService {
	return &customerService{
		customerRepo: customerRepo,
	}
}

func (s *customerService) Register(ctx context.Context, customer *models.Customer) (*models.CustomerWithAPIKey, error) {
	_, err := s.customerRepo.FindByEmail(ctx, customer.Email)
	switch {
	case err == nil:
		return nil, ErrEmailTaken
	case !errors.Is(err, repository.ErrNotFound):
		return nil, fmt.Errorf("failed to check email: %w", err)
	}

	apiKey, err := generateAPIKey()
	if err != nil {
		return nil, fmt.Errorf("failed to generate API key: %w", err)
	}

	customer.IsActive = true
	err = s.customerRepo.CreateWithWatermark(ctx, customer, repository.HashAPIKey(apiKey))
	if errors.Is(err, repository.ErrConflict) {
		return nil, ErrEmailTaken
	}
	if err != nil {
		return nil, fmt.Errorf("failed to register customer: %w", err)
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
	newAPIKey, err := generateAPIKey()
	if err != nil {
		return "", fmt.Errorf("failed to generate API key: %w", err)
	}

	err = s.customerRepo.RegenerateAPIKey(ctx, id, repository.HashAPIKey(newAPIKey))
	if err != nil {
		return "", fmt.Errorf("failed to regenerate API key: %w", err)
	}

	return newAPIKey, nil
}

func (s *customerService) Update(ctx context.Context, customer *models.Customer) error {
	err := s.customerRepo.Update(ctx, customer)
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
