package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type LLMModelRepository interface {
	ListAll(ctx context.Context) ([]*models.LLMModel, error)
	ListCurrent(ctx context.Context) ([]*models.LLMModel, error)
	CreateVersion(ctx context.Context, m *models.LLMModel) (*models.LLMModel, error)
	PatchCurrent(ctx context.Context, provider, model string, patch LLMModelPatch) (*models.LLMModel, error)
}

// LLMModelPatch holds the fields to overwrite on the open price version; nil fields are left unchanged.
type LLMModelPatch struct {
	ProviderDisplayName   *string
	ModelDisplayName      *string
	InputCostPer1M        *float64
	OutputCostPer1M       *float64
	CachedInputCostPer1M  *float64
	CacheWriteCostPer1M   *float64
	CacheWrite1hCostPer1M *float64
	BatchMultiplier       *float64
}

func (p LLMModelPatch) IsEmpty() bool {
	return p.ProviderDisplayName == nil && p.ModelDisplayName == nil &&
		p.InputCostPer1M == nil && p.OutputCostPer1M == nil &&
		p.CachedInputCostPer1M == nil && p.CacheWriteCostPer1M == nil &&
		p.CacheWrite1hCostPer1M == nil && p.BatchMultiplier == nil
}

const llmModelColumns = `
	provider, model, provider_display_name, model_display_name,
	input_cost_per_1m::float8, output_cost_per_1m::float8,
	cached_input_cost_per_1m::float8, cache_write_cost_per_1m::float8, cache_write_1h_cost_per_1m::float8,
	batch_multiplier::float8, effective_from, effective_to`

type llmModelRepository struct {
	db *pgxpool.Pool
}

func NewLLMModelRepository(db *pgxpool.Pool) LLMModelRepository {
	return &llmModelRepository{db: db}
}

func scanLLMModel(row pgx.Row) (*models.LLMModel, error) {
	var m models.LLMModel
	err := row.Scan(
		&m.Provider, &m.Model, &m.ProviderDisplayName, &m.ModelDisplayName,
		&m.InputCostPer1M, &m.OutputCostPer1M,
		&m.CachedInputCostPer1M, &m.CacheWriteCostPer1M, &m.CacheWrite1hCostPer1M,
		&m.BatchMultiplier, &m.EffectiveFrom, &m.EffectiveTo,
	)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *llmModelRepository) list(ctx context.Context, query string) ([]*models.LLMModel, error) {
	rows, err := r.db.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	llmModels := []*models.LLMModel{}
	for rows.Next() {
		m, err := scanLLMModel(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan model: %w", err)
		}
		llmModels = append(llmModels, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return llmModels, nil
}

func (r *llmModelRepository) ListAll(ctx context.Context) ([]*models.LLMModel, error) {
	llmModels, err := r.list(ctx, `
		SELECT `+llmModelColumns+`
		FROM llm_meter.llm_model
		ORDER BY provider, model, effective_from DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("failed to list models: %w", err)
	}
	return llmModels, nil
}

func (r *llmModelRepository) ListCurrent(ctx context.Context) ([]*models.LLMModel, error) {
	llmModels, err := r.list(ctx, `
		SELECT `+llmModelColumns+`
		FROM llm_meter.llm_model
		WHERE effective_to IS NULL
		ORDER BY provider, model
	`)
	if err != nil {
		return nil, fmt.Errorf("failed to list current models: %w", err)
	}
	return llmModels, nil
}

// CreateVersion closes the open version of (provider, model), if any, at m.EffectiveFrom
// and inserts m as the new open version. Returns ErrConflict when m.EffectiveFrom is not
// after the open version's effective_from.
func (r *llmModelRepository) CreateVersion(ctx context.Context, m *models.LLMModel) (*models.LLMModel, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	open, err := scanLLMModel(tx.QueryRow(ctx, `
		SELECT `+llmModelColumns+`
		FROM llm_meter.llm_model
		WHERE provider = $1 AND model = $2 AND effective_to IS NULL
		FOR UPDATE
	`, m.Provider, m.Model))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("failed to load open version: %w", err)
	}

	if open != nil {
		if !m.EffectiveFrom.After(open.EffectiveFrom) {
			return nil, &conflictError{msg: fmt.Sprintf(
				"effective_from must be after the current version's effective_from (%s)",
				open.EffectiveFrom.UTC().Format(time.RFC3339))}
		}
		if m.ProviderDisplayName == nil {
			m.ProviderDisplayName = open.ProviderDisplayName
		}
		if m.ModelDisplayName == nil {
			m.ModelDisplayName = open.ModelDisplayName
		}
		if _, err := tx.Exec(ctx, `
			UPDATE llm_meter.llm_model
			SET effective_to = $3
			WHERE provider = $1 AND model = $2 AND effective_to IS NULL
		`, m.Provider, m.Model, m.EffectiveFrom); err != nil {
			return nil, fmt.Errorf("failed to close open version: %w", err)
		}
	}

	created, err := scanLLMModel(tx.QueryRow(ctx, `
		INSERT INTO llm_meter.llm_model (
			provider, model, provider_display_name, model_display_name,
			input_cost_per_1m, output_cost_per_1m,
			cached_input_cost_per_1m, cache_write_cost_per_1m, cache_write_1h_cost_per_1m,
			batch_multiplier, effective_from, effective_to
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, NULL)
		RETURNING `+llmModelColumns,
		m.Provider, m.Model, m.ProviderDisplayName, m.ModelDisplayName,
		m.InputCostPer1M, m.OutputCostPer1M,
		m.CachedInputCostPer1M, m.CacheWriteCostPer1M, m.CacheWrite1hCostPer1M,
		m.BatchMultiplier, m.EffectiveFrom,
	))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, &conflictError{msg: "a price version for this model with the same effective_from already exists or was created concurrently"}
		}
		return nil, fmt.Errorf("failed to insert version: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit transaction: %w", err)
	}
	return created, nil
}

// PatchCurrent updates the open version of (provider, model) in place.
// Returns ErrNotFound when there is no open version.
func (r *llmModelRepository) PatchCurrent(ctx context.Context, provider, model string, patch LLMModelPatch) (*models.LLMModel, error) {
	sets := []string{}
	args := []any{provider, model}
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if patch.ProviderDisplayName != nil {
		add("provider_display_name", *patch.ProviderDisplayName)
	}
	if patch.ModelDisplayName != nil {
		add("model_display_name", *patch.ModelDisplayName)
	}
	if patch.InputCostPer1M != nil {
		add("input_cost_per_1m", *patch.InputCostPer1M)
	}
	if patch.OutputCostPer1M != nil {
		add("output_cost_per_1m", *patch.OutputCostPer1M)
	}
	if patch.CachedInputCostPer1M != nil {
		add("cached_input_cost_per_1m", *patch.CachedInputCostPer1M)
	}
	if patch.CacheWriteCostPer1M != nil {
		add("cache_write_cost_per_1m", *patch.CacheWriteCostPer1M)
	}
	if patch.CacheWrite1hCostPer1M != nil {
		add("cache_write_1h_cost_per_1m", *patch.CacheWrite1hCostPer1M)
	}
	if patch.BatchMultiplier != nil {
		add("batch_multiplier", *patch.BatchMultiplier)
	}
	if len(sets) == 0 {
		return nil, errors.New("patch has no fields")
	}

	updated, err := scanLLMModel(r.db.QueryRow(ctx, `
		UPDATE llm_meter.llm_model
		SET `+strings.Join(sets, ", ")+`
		WHERE provider = $1 AND model = $2 AND effective_to IS NULL
		RETURNING `+llmModelColumns,
		args...,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to patch open version: %w", err)
	}
	return updated, nil
}
