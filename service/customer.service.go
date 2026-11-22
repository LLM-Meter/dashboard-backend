package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
	"golang.org/x/crypto/bcrypt"
)

var (
	// ErrEmailTaken is returned by Register when an account with the email already exists.
	ErrEmailTaken = apperr.Conflict("an account with this email already exists")
	// ErrInvalidCredentials is returned by Login for an unknown email or a wrong password alike.
	ErrInvalidCredentials = apperr.Unauthorized("Invalid email or password")
	ErrAccountInactive    = apperr.Forbidden("Account is inactive")
	ErrAPIKeyExists       = apperr.Conflict("an API key already exists; rotate it instead")
	ErrNoAPIKey           = apperr.NotFound("no API key exists yet; create one first")
)

// apiKeyPrefixLen is how much of a key is stored in clear so the dashboard can identify it.
const apiKeyPrefixLen = 12

// dummyPasswordHash is compared against when the email is unknown, so a failed login
// takes the same time whether or not the account exists.
var dummyPasswordHash, _ = bcrypt.GenerateFromPassword([]byte("llm-meter-dummy-password"), bcrypt.DefaultCost)

type APIKeyResult struct {
	APIKey    string    `json:"api_key"`
	Prefix    string    `json:"prefix"`
	CreatedAt time.Time `json:"created_at"`
}

type CustomerService interface {
	Register(ctx context.Context, customer *models.Customer, password string) (*models.Customer, error)
	Login(ctx context.Context, email, password string) (*models.Customer, error)
	GetByID(ctx context.Context, id int64) (*models.CustomerResponse, error)
	CreateAPIKey(ctx context.Context, id int64) (*APIKeyResult, error)
	RotateAPIKey(ctx context.Context, id int64) (*APIKeyResult, error)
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

func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func (s *customerService) Register(ctx context.Context, customer *models.Customer, password string) (*models.Customer, error) {
	customer.Email = NormalizeEmail(customer.Email)

	_, err := s.customerRepo.FindByEmail(ctx, customer.Email)
	switch {
	case err == nil:
		return nil, ErrEmailTaken
	case !errors.Is(err, repository.ErrNotFound):
		return nil, fmt.Errorf("failed to check email: %w", err)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}

	customer.PasswordHash = string(hash)
	customer.IsActive = true
	err = s.customerRepo.CreateWithWatermark(ctx, customer)
	if errors.Is(err, repository.ErrConflict) {
		return nil, ErrEmailTaken
	}
	if err != nil {
		return nil, fmt.Errorf("failed to register customer: %w", err)
	}

	return customer, nil
}

func (s *customerService) Login(ctx context.Context, email, password string) (*models.Customer, error) {
	customer, err := s.customerRepo.FindByEmail(ctx, NormalizeEmail(email))
	if errors.Is(err, repository.ErrNotFound) {
		_ = bcrypt.CompareHashAndPassword(dummyPasswordHash, []byte(password))
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, fmt.Errorf("failed to find customer: %w", err)
	}

	if bcrypt.CompareHashAndPassword([]byte(customer.PasswordHash), []byte(password)) != nil {
		return nil, ErrInvalidCredentials
	}
	if !customer.IsActive {
		return nil, ErrAccountInactive
	}
	return customer, nil
}

func (s *customerService) GetByID(ctx context.Context, id int64) (*models.CustomerResponse, error) {
	customer, err := s.customerRepo.FindByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to get customer: %w", err)
	}

	response := models.NewCustomerResponse(customer)
	return &response, nil
}

func (s *customerService) CreateAPIKey(ctx context.Context, id int64) (*APIKeyResult, error) {
	key, err := generateAPIKey()
	if err != nil {
		return nil, fmt.Errorf("failed to generate API key: %w", err)
	}

	createdAt, err := s.customerRepo.CreateAPIKey(ctx, id, repository.HashAPIKey(key), key[:apiKeyPrefixLen])
	if errors.Is(err, repository.ErrConflict) {
		return nil, ErrAPIKeyExists
	}
	if err != nil {
		return nil, fmt.Errorf("failed to create API key: %w", err)
	}

	return &APIKeyResult{APIKey: key, Prefix: key[:apiKeyPrefixLen], CreatedAt: createdAt}, nil
}

func (s *customerService) RotateAPIKey(ctx context.Context, id int64) (*APIKeyResult, error) {
	key, err := generateAPIKey()
	if err != nil {
		return nil, fmt.Errorf("failed to generate API key: %w", err)
	}

	createdAt, err := s.customerRepo.RotateAPIKey(ctx, id, repository.HashAPIKey(key), key[:apiKeyPrefixLen])
	if errors.Is(err, repository.ErrNotFound) {
		return nil, ErrNoAPIKey
	}
	if err != nil {
		return nil, fmt.Errorf("failed to rotate API key: %w", err)
	}

	return &APIKeyResult{APIKey: key, Prefix: key[:apiKeyPrefixLen], CreatedAt: createdAt}, nil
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
