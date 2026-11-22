package handler

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
	"github.com/LLM-Meter/dashboard-backend/response"
	"github.com/LLM-Meter/dashboard-backend/service"
)

const (
	maxAdminBodyBytes      = 64 << 10
	defaultBatchMultiplier = 0.5
)

type AdminHandler struct {
	service service.LLMModelAdminService
}

func NewAdminHandler(service service.LLMModelAdminService) *AdminHandler {
	return &AdminHandler{service: service}
}

// ListLLMModels returns open price versions, or every version with include_history=true.
func (h *AdminHandler) ListLLMModels(w http.ResponseWriter, r *http.Request) {
	includeHistory := false
	if v := r.URL.Query().Get("include_history"); v != "" {
		parsed, err := strconv.ParseBool(v)
		if err != nil {
			response.Error(w, r, apperr.Validation([]apperr.FieldError{apperr.Field("include_history", "include_history must be true or false")}))
			return
		}
		includeHistory = parsed
	}

	rows, err := h.service.List(r.Context(), includeHistory)
	if err != nil {
		response.Error(w, r, err)
		return
	}

	resp := dtos.ListLLMModelsResponse{LLMModels: make([]models.LLMModel, len(rows))}
	for i, row := range rows {
		resp.LLMModels[i] = *row
	}
	response.OK(w, resp)
}

// CreateLLMModelVersion adds a new price version and closes the current one at its effective_from.
func (h *AdminHandler) CreateLLMModelVersion(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAdminBodyBytes)
	var req dtos.CreateLLMModelVersionRequest
	if err := decodeJSON(r, &req); err != nil {
		response.Error(w, r, err)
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
		response.Error(w, r, apperr.Validation(errs))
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

	created, err := h.service.CreateVersion(r.Context(), &models.LLMModel{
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
		response.Error(w, r, err)
		return
	}
	response.Created(w, created)
}

// PatchLLMModel fixes the currently open price version in place (e.g. typos).
// It does NOT re-price already stored events; create a new version for real price changes.
func (h *AdminHandler) PatchLLMModel(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAdminBodyBytes)
	var req dtos.PatchLLMModelRequest
	if err := decodeJSON(r, &req); err != nil {
		response.Error(w, r, err)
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
		errs = append(errs, apperr.Field("body", "at least one price or display field must be provided"))
	}
	if len(errs) > 0 {
		response.Error(w, r, apperr.Validation(errs))
		return
	}

	updated, err := h.service.PatchCurrent(r.Context(), provider, model, patch)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.OK(w, updated)
}

func validateModelKey(rawProvider, rawModel string) (string, string, []apperr.FieldError) {
	var errs []apperr.FieldError
	provider := strings.ToLower(strings.TrimSpace(rawProvider))
	model := strings.ToLower(strings.TrimSpace(rawModel))
	if provider == "" {
		errs = append(errs, apperr.Field("provider", "provider is required"))
	}
	switch {
	case model == "":
		errs = append(errs, apperr.Field("model", "model is required"))
	case strings.IndexFunc(model, unicode.IsSpace) >= 0:
		errs = append(errs, apperr.Field("model", "model must not contain whitespace"))
	}
	return provider, model, errs
}

func requiredPrice(field string, v *float64) []apperr.FieldError {
	if v == nil {
		return []apperr.FieldError{{Field: field, Message: fmt.Sprintf("%s is required", field)}}
	}
	return optionalPrice(field, v)
}

func optionalPrice(field string, v *float64) []apperr.FieldError {
	if v != nil && *v < 0 {
		return []apperr.FieldError{{Field: field, Message: fmt.Sprintf("%s must be greater than or equal to 0", field)}}
	}
	return nil
}

func validBatchMultiplier(v *float64) []apperr.FieldError {
	if v != nil && (*v <= 0 || *v > 1) {
		return []apperr.FieldError{{Field: "batch_multiplier", Message: "batch_multiplier must be greater than 0 and at most 1"}}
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
