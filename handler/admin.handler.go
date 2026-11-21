package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
	"github.com/LLM-Meter/dashboard-backend/service"
)

const (
	maxAdminBodyBytes      = 64 << 10
	defaultBatchMultiplier = 0.5
)

type AdminHandler struct {
	llmModelRepo repository.LLMModelRepository
	pricing      service.PricingService
}

func NewAdminHandler(llmModelRepo repository.LLMModelRepository, pricing service.PricingService) *AdminHandler {
	return &AdminHandler{llmModelRepo: llmModelRepo, pricing: pricing}
}

// ListLLMModels returns open price versions, or every version with include_history=true.
func (h *AdminHandler) ListLLMModels(w http.ResponseWriter, r *http.Request) {
	includeHistory := false
	if v := r.URL.Query().Get("include_history"); v != "" {
		parsed, err := strconv.ParseBool(v)
		if err != nil {
			RespondWithValidationErrors(w, []ValidationError{{Field: "include_history", Message: "include_history must be true or false"}})
			return
		}
		includeHistory = parsed
	}

	var rows []*models.LLMModel
	var err error
	if includeHistory {
		rows, err = h.llmModelRepo.ListAll(r.Context())
	} else {
		rows, err = h.llmModelRepo.ListCurrent(r.Context())
	}
	if err != nil {
		log.Printf("admin list llm models: %v", err)
		RespondWithInternalError(w)
		return
	}

	resp := dtos.ListLLMModelsResponse{LLMModels: make([]models.LLMModel, len(rows))}
	for i, row := range rows {
		resp.LLMModels[i] = *row
	}
	RespondWithSuccess(w, resp)
}

// CreateLLMModelVersion adds a new price version and closes the current one at its effective_from.
func (h *AdminHandler) CreateLLMModelVersion(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAdminBodyBytes)
	var req dtos.CreateLLMModelVersionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondWithDecodeError(w, err)
		return
	}

	provider, model, errs := validateModelKey(req.Provider, req.Model)
	errs = append(errs, requiredPrice("input_cost_per_1m", req.InputCostPer1M)...)
	errs = append(errs, requiredPrice("output_cost_per_1m", req.OutputCostPer1M)...)
	errs = append(errs, optionalPrice("cached_input_cost_per_1m", req.CachedInputCostPer1M)...)
	errs = append(errs, optionalPrice("cache_write_cost_per_1m", req.CacheWriteCostPer1M)...)
	errs = append(errs, optionalPrice("cache_write_1h_cost_per_1m", req.CacheWrite1hCostPer1M)...)
	errs = append(errs, validBatchMultiplier(req.BatchMultiplier)...)
	if len(errs) > 0 {
		RespondWithValidationErrors(w, errs)
		return
	}

	batchMultiplier := defaultBatchMultiplier
	if req.BatchMultiplier != nil {
		batchMultiplier = *req.BatchMultiplier
	}
	effectiveFrom := time.Now().UTC()
	if req.EffectiveFrom != nil {
		effectiveFrom = req.EffectiveFrom.UTC()
	}

	created, err := h.llmModelRepo.CreateVersion(r.Context(), &models.LLMModel{
		Provider:              provider,
		Model:                 model,
		ProviderDisplayName:   trimmedOrNil(req.ProviderDisplayName),
		ModelDisplayName:      trimmedOrNil(req.ModelDisplayName),
		InputCostPer1M:        *req.InputCostPer1M,
		OutputCostPer1M:       *req.OutputCostPer1M,
		CachedInputCostPer1M:  req.CachedInputCostPer1M,
		CacheWriteCostPer1M:   req.CacheWriteCostPer1M,
		CacheWrite1hCostPer1M: req.CacheWrite1hCostPer1M,
		BatchMultiplier:       batchMultiplier,
		EffectiveFrom:         effectiveFrom,
	})
	if err != nil {
		if errors.Is(err, repository.ErrConflict) {
			RespondWithError(w, http.StatusConflict, err.Error())
			return
		}
		log.Printf("admin create llm model version: %v", err)
		RespondWithInternalError(w)
		return
	}

	h.pricing.Invalidate()
	RespondWithCreated(w, created)
}

// PatchLLMModel fixes the currently open price version in place (e.g. typos).
// It does NOT re-price already stored events; create a new version for real price changes.
func (h *AdminHandler) PatchLLMModel(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAdminBodyBytes)
	var req dtos.PatchLLMModelRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondWithDecodeError(w, err)
		return
	}

	provider, model, errs := validateModelKey(req.Provider, req.Model)
	errs = append(errs, optionalPrice("input_cost_per_1m", req.InputCostPer1M)...)
	errs = append(errs, optionalPrice("output_cost_per_1m", req.OutputCostPer1M)...)
	errs = append(errs, optionalPrice("cached_input_cost_per_1m", req.CachedInputCostPer1M)...)
	errs = append(errs, optionalPrice("cache_write_cost_per_1m", req.CacheWriteCostPer1M)...)
	errs = append(errs, optionalPrice("cache_write_1h_cost_per_1m", req.CacheWrite1hCostPer1M)...)
	errs = append(errs, validBatchMultiplier(req.BatchMultiplier)...)

	patch := repository.LLMModelPatch{
		ProviderDisplayName:   trimmedOrNil(req.ProviderDisplayName),
		ModelDisplayName:      trimmedOrNil(req.ModelDisplayName),
		InputCostPer1M:        req.InputCostPer1M,
		OutputCostPer1M:       req.OutputCostPer1M,
		CachedInputCostPer1M:  req.CachedInputCostPer1M,
		CacheWriteCostPer1M:   req.CacheWriteCostPer1M,
		CacheWrite1hCostPer1M: req.CacheWrite1hCostPer1M,
		BatchMultiplier:       req.BatchMultiplier,
	}
	if len(errs) == 0 && patch.IsEmpty() {
		errs = append(errs, ValidationError{Field: "body", Message: "at least one price or display field must be provided"})
	}
	if len(errs) > 0 {
		RespondWithValidationErrors(w, errs)
		return
	}

	updated, err := h.llmModelRepo.PatchCurrent(r.Context(), provider, model, patch)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			RespondWithError(w, http.StatusNotFound, "No current price version for this provider and model")
			return
		}
		log.Printf("admin patch llm model: %v", err)
		RespondWithInternalError(w)
		return
	}

	h.pricing.Invalidate()
	RespondWithSuccess(w, updated)
}

func validateModelKey(rawProvider, rawModel string) (string, string, []ValidationError) {
	var errs []ValidationError
	provider := strings.ToLower(strings.TrimSpace(rawProvider))
	model := strings.ToLower(strings.TrimSpace(rawModel))
	if provider == "" {
		errs = append(errs, ValidationError{Field: "provider", Message: "provider is required"})
	}
	switch {
	case model == "":
		errs = append(errs, ValidationError{Field: "model", Message: "model is required"})
	case strings.IndexFunc(model, unicode.IsSpace) >= 0:
		errs = append(errs, ValidationError{Field: "model", Message: "model must not contain whitespace"})
	}
	return provider, model, errs
}

func requiredPrice(field string, v *float64) []ValidationError {
	if v == nil {
		return []ValidationError{{Field: field, Message: fmt.Sprintf("%s is required", field)}}
	}
	return optionalPrice(field, v)
}

func optionalPrice(field string, v *float64) []ValidationError {
	if v != nil && *v < 0 {
		return []ValidationError{{Field: field, Message: fmt.Sprintf("%s must be greater than or equal to 0", field)}}
	}
	return nil
}

func validBatchMultiplier(v *float64) []ValidationError {
	if v != nil && (*v <= 0 || *v > 1) {
		return []ValidationError{{Field: "batch_multiplier", Message: "batch_multiplier must be greater than 0 and at most 1"}}
	}
	return nil
}

func trimmedOrNil(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}
