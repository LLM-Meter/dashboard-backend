package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type CustomerRepository interface {
	CreateWithWatermark(ctx context.Context, customer *models.Customer, apiKeyHash string) error
	FindByID(ctx context.Context, id int64) (*models.Customer, error)
	FindByEmail(ctx context.Context, email string) (*models.Customer, error)
	FindByAPIKey(ctx context.Context, apiKey string) (*models.Customer, error)
	UpdateLastUsedAt(ctx context.Context, id int64) error
	RegenerateAPIKey(ctx context.Context, id int64, newAPIKeyHash string) error
	Update(ctx context.Context, customer *models.Customer) error
}

// customerColumns matches the Scan order used below; optional contact fields are nullable in the schema.
const customerColumns = `id, name, email,
		       COALESCE(phone, ''), COALESCE(address, ''), COALESCE(city, ''), COALESCE(state, ''),
		       COALESCE(zip, ''), COALESCE(country, ''),
		       api_key_hash, is_active, last_used_at, created_at, updated_at`

type customerRepository struct {
	db *pgxpool.Pool
}

func NewCustomerRepository(db *pgxpool.Pool) CustomerRepository {
	return &customerRepository{db: db}
}

// CreateWithWatermark inserts the customer and its aggregation watermark in one transaction,
// so a customer is never left without a watermark (and therefore never aggregated).
// A duplicate email returns ErrConflict.
func (r *customerRepository) CreateWithWatermark(ctx context.Context, customer *models.Customer, apiKeyHash string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	err = tx.QueryRow(ctx, `
		INSERT INTO llm_meter.customers (name, email, phone, address, city, state, zip, country, api_key_hash, is_active)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id, created_at, updated_at
	`,
		customer.Name, customer.Email, customer.Phone, customer.Address,
		customer.City, customer.State, customer.Zip, customer.Country,
		apiKeyHash, customer.IsActive,
	).Scan(&customer.ID, &customer.CreatedAt, &customer.UpdatedAt)
	if isUniqueViolation(err, "customers_email_key") {
		return ErrConflict
	}
	if err != nil {
		return fmt.Errorf("failed to create customer: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO llm_meter.aggregation_watermark (aggregation_name, customer_id, last_processed_ingested_at)
		VALUES ($1, $2, NULL)
	`, DailyCostAggregationName, customer.ID); err != nil {
		return fmt.Errorf("failed to create aggregation watermark: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit customer: %w", err)
	}
	customer.APIKeyHash = apiKeyHash
	return nil
}

func (r *customerRepository) FindByID(ctx context.Context, id int64) (*models.Customer, error) {
	query := `
		SELECT ` + customerColumns + `
		FROM llm_meter.customers
		WHERE id = $1
	`

	customer := &models.Customer{}
	err := r.db.QueryRow(ctx, query, id).Scan(
		&customer.ID, &customer.Name, &customer.Email, &customer.Phone,
		&customer.Address, &customer.City, &customer.State, &customer.Zip,
		&customer.Country, &customer.APIKeyHash, &customer.IsActive,
		&customer.LastUsedAt, &customer.CreatedAt, &customer.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to find customer: %w", err)
	}

	return customer, nil
}

func (r *customerRepository) FindByEmail(ctx context.Context, email string) (*models.Customer, error) {
	query := `
		SELECT ` + customerColumns + `
		FROM llm_meter.customers
		WHERE email = $1
	`

	customer := &models.Customer{}
	err := r.db.QueryRow(ctx, query, email).Scan(
		&customer.ID, &customer.Name, &customer.Email, &customer.Phone,
		&customer.Address, &customer.City, &customer.State, &customer.Zip,
		&customer.Country, &customer.APIKeyHash, &customer.IsActive,
		&customer.LastUsedAt, &customer.CreatedAt, &customer.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to find customer by email: %w", err)
	}

	return customer, nil
}

func (r *customerRepository) FindByAPIKey(ctx context.Context, apiKey string) (*models.Customer, error) {
	query := `
		SELECT ` + customerColumns + `
		FROM llm_meter.customers
		WHERE api_key_hash = $1
	`

	customer := &models.Customer{}
	err := r.db.QueryRow(ctx, query, HashAPIKey(apiKey)).Scan(
		&customer.ID, &customer.Name, &customer.Email, &customer.Phone,
		&customer.Address, &customer.City, &customer.State, &customer.Zip,
		&customer.Country, &customer.APIKeyHash, &customer.IsActive,
		&customer.LastUsedAt, &customer.CreatedAt, &customer.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to find customer by API key: %w", err)
	}

	return customer, nil
}

func (r *customerRepository) UpdateLastUsedAt(ctx context.Context, id int64) error {
	query := `
		UPDATE llm_meter.customers
		SET last_used_at = $1
		WHERE id = $2
	`

	_, err := r.db.Exec(ctx, query, time.Now(), id)
	if err != nil {
		return fmt.Errorf("failed to update last_used_at: %w", err)
	}

	return nil
}

func (r *customerRepository) RegenerateAPIKey(ctx context.Context, id int64, newAPIKeyHash string) error {
	query := `
		UPDATE llm_meter.customers
		SET api_key_hash = $1, updated_at = NOW()
		WHERE id = $2
	`

	result, err := r.db.Exec(ctx, query, newAPIKeyHash, id)
	if err != nil {
		return fmt.Errorf("failed to regenerate API key: %w", err)
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}

	return nil
}

func (r *customerRepository) Update(ctx context.Context, customer *models.Customer) error {
	query := `
		UPDATE llm_meter.customers
		SET name = $1, phone = $2, address = $3, city = $4, state = $5,
		    zip = $6, country = $7, updated_at = NOW()
		WHERE id = $8
		RETURNING updated_at
	`

	err := r.db.QueryRow(
		ctx, query,
		customer.Name, customer.Phone, customer.Address, customer.City,
		customer.State, customer.Zip, customer.Country,
		customer.ID,
	).Scan(&customer.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("failed to update customer: %w", err)
	}

	return nil
}
