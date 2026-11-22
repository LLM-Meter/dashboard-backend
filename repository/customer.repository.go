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
	CreateWithWatermark(ctx context.Context, customer *models.Customer) error
	FindByID(ctx context.Context, id int64) (*models.Customer, error)
	FindByEmail(ctx context.Context, email string) (*models.Customer, error)
	FindByAPIKey(ctx context.Context, apiKey string) (*models.Customer, error)
	UpdateLastUsedAt(ctx context.Context, id int64) error
	// CreateAPIKey sets the first API key; ErrConflict if the customer already has one.
	CreateAPIKey(ctx context.Context, id int64, apiKeyHash, apiKeyPrefix string) (time.Time, error)
	// RotateAPIKey replaces the existing API key; ErrNotFound if the customer has none.
	RotateAPIKey(ctx context.Context, id int64, apiKeyHash, apiKeyPrefix string) (time.Time, error)
	Update(ctx context.Context, customer *models.Customer) error
}

// customerColumns matches scanCustomer; optional contact fields are nullable in the schema.
const customerColumns = `id, name, email,
		       COALESCE(phone, ''), COALESCE(address, ''), COALESCE(city, ''), COALESCE(state, ''),
		       COALESCE(zip, ''), COALESCE(country, ''),
		       password_hash, api_key_hash, api_key_prefix, api_key_created_at,
		       is_active, last_used_at, created_at, updated_at`

type customerRepository struct {
	db *pgxpool.Pool
}

func NewCustomerRepository(db *pgxpool.Pool) CustomerRepository {
	return &customerRepository{db: db}
}

func scanCustomer(row pgx.Row) (*models.Customer, error) {
	c := &models.Customer{}
	err := row.Scan(
		&c.ID, &c.Name, &c.Email, &c.Phone,
		&c.Address, &c.City, &c.State, &c.Zip, &c.Country,
		&c.PasswordHash, &c.APIKeyHash, &c.APIKeyPrefix, &c.APIKeyCreatedAt,
		&c.IsActive, &c.LastUsedAt, &c.CreatedAt, &c.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return c, nil
}

// CreateWithWatermark inserts the customer and its aggregation watermark in one transaction,
// so a customer is never left without a watermark (and therefore never aggregated).
// A duplicate email returns ErrConflict.
func (r *customerRepository) CreateWithWatermark(ctx context.Context, customer *models.Customer) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	err = tx.QueryRow(ctx, `
		INSERT INTO llm_meter.customers (name, email, phone, address, city, state, zip, country, password_hash, is_active)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id, created_at, updated_at
	`,
		customer.Name, customer.Email, customer.Phone, customer.Address,
		customer.City, customer.State, customer.Zip, customer.Country,
		customer.PasswordHash, customer.IsActive,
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
	return nil
}

func (r *customerRepository) FindByID(ctx context.Context, id int64) (*models.Customer, error) {
	c, err := scanCustomer(r.db.QueryRow(ctx, `
		SELECT `+customerColumns+`
		FROM llm_meter.customers
		WHERE id = $1
	`, id))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, fmt.Errorf("failed to find customer: %w", err)
	}
	return c, err
}

// FindByEmail expects an already-normalized (trimmed, lower-case) email.
func (r *customerRepository) FindByEmail(ctx context.Context, email string) (*models.Customer, error) {
	c, err := scanCustomer(r.db.QueryRow(ctx, `
		SELECT `+customerColumns+`
		FROM llm_meter.customers
		WHERE email = $1
	`, email))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, fmt.Errorf("failed to find customer by email: %w", err)
	}
	return c, err
}

func (r *customerRepository) FindByAPIKey(ctx context.Context, apiKey string) (*models.Customer, error) {
	c, err := scanCustomer(r.db.QueryRow(ctx, `
		SELECT `+customerColumns+`
		FROM llm_meter.customers
		WHERE api_key_hash = $1
	`, HashAPIKey(apiKey)))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, fmt.Errorf("failed to find customer by API key: %w", err)
	}
	return c, err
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

func (r *customerRepository) CreateAPIKey(ctx context.Context, id int64, apiKeyHash, apiKeyPrefix string) (time.Time, error) {
	createdAt, err := r.setAPIKey(ctx, id, apiKeyHash, apiKeyPrefix, false)
	if errors.Is(err, ErrNotFound) {
		return time.Time{}, ErrConflict
	}
	return createdAt, err
}

func (r *customerRepository) RotateAPIKey(ctx context.Context, id int64, apiKeyHash, apiKeyPrefix string) (time.Time, error) {
	return r.setAPIKey(ctx, id, apiKeyHash, apiKeyPrefix, true)
}

// setAPIKey writes the key only when the customer's current key presence equals hasKey,
// so create and rotate can't race each other into the wrong state. last_used_at is reset
// because it describes the key, not the account.
func (r *customerRepository) setAPIKey(ctx context.Context, id int64, apiKeyHash, apiKeyPrefix string, hasKey bool) (time.Time, error) {
	var createdAt time.Time
	err := r.db.QueryRow(ctx, `
		UPDATE llm_meter.customers
		SET api_key_hash = $1, api_key_prefix = $2, api_key_created_at = NOW(),
		    last_used_at = NULL, updated_at = NOW()
		WHERE id = $3 AND (api_key_hash IS NOT NULL) = $4
		RETURNING api_key_created_at
	`, apiKeyHash, apiKeyPrefix, id, hasKey).Scan(&createdAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, ErrNotFound
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("failed to set API key: %w", err)
	}
	return createdAt, nil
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
