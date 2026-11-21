package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/middleware"
	"github.com/LLM-Meter/dashboard-backend/repository"
	"github.com/LLM-Meter/dashboard-backend/service"
	"github.com/go-chi/chi/v5"
)

type DashboardHandler struct {
	service service.DashboardService
}

func NewDashboardHandler(service service.DashboardService) *DashboardHandler {
	return &DashboardHandler{service: service}
}

func (h *DashboardHandler) GetCostOverview(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	var req dtos.CostOverviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondWithError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	errs := validateDateRange(req.StartDate, req.EndDate)
	errs = append(errs, ValidateStruct(&req)...)
	for i, card := range req.Cards {
		switch {
		case card.CardType == "provider" && card.ProviderName == "":
			errs = append(errs, ValidationError{Field: fmt.Sprintf("cards[%d].provider_name", i), Message: "provider_name is required for provider cards"})
		case card.CardType == "dimension" && card.DimensionName == "":
			errs = append(errs, ValidationError{Field: fmt.Sprintf("cards[%d].dimension_name", i), Message: "dimension_name is required for dimension cards"})
		}
	}
	if len(errs) > 0 {
		RespondWithValidationErrors(w, errs)
		return
	}

	if len(req.Cards) == 0 || len(req.Cards) > 5 {
		RespondWithError(w, http.StatusBadRequest, "Cards must be between 1 and 5")
		return
	}

	resp, err := h.service.GetCostOverview(r.Context(), customerID, &req)
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}
	RespondWithSuccess(w, resp)
}

func (h *DashboardHandler) GetTotalCostTimeseries(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	start, end, errs := parseDateRange(r)
	if len(errs) > 0 {
		RespondWithValidationErrors(w, errs)
		return
	}
	req := dtos.TotalCostTimeseriesRequest{StartDate: start, EndDate: end}

	resp, err := h.service.GetTotalCostTimeseries(r.Context(), customerID, &req)
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}
	RespondWithSuccess(w, resp)
}

func (h *DashboardHandler) GetAICostTimeseriesByDimension(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	start, end, errs := parseDateRange(r)
	dimension, dimErrs := parseDimension(r)
	errs = append(errs, dimErrs...)
	if len(errs) > 0 {
		RespondWithValidationErrors(w, errs)
		return
	}
	req := dtos.AICostTimeseriesByDimensionRequest{StartDate: start, EndDate: end, Dimension: dimension}

	resp, err := h.service.GetAICostTimeseriesByDimension(r.Context(), customerID, &req)
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}
	RespondWithSuccess(w, resp)
}

func (h *DashboardHandler) GetTotalAICostByDimension(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	start, end, errs := parseDateRange(r)
	dimension, dimErrs := parseDimension(r)
	errs = append(errs, dimErrs...)
	if len(errs) > 0 {
		RespondWithValidationErrors(w, errs)
		return
	}
	req := dtos.TotalAICostByDimensionRequest{StartDate: start, EndDate: end, Dimension: dimension}

	resp, err := h.service.GetTotalAICostByDimension(r.Context(), customerID, &req)
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}
	RespondWithSuccess(w, resp)
}

func (h *DashboardHandler) GetLLMModels(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	resp, err := h.service.GetLLMModels(r.Context(), customerID)
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}
	RespondWithSuccess(w, resp)
}

func (h *DashboardHandler) GetAggregators(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	resp, err := h.service.GetAggregators(r.Context(), customerID)
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}
	RespondWithSuccess(w, resp)
}

func (h *DashboardHandler) GetOverviewCards(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	resp, err := h.service.GetOverviewCards(r.Context(), customerID)
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}
	RespondWithSuccess(w, resp)
}

func (h *DashboardHandler) CreateOverviewCard(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	var req dtos.CreateOverviewCardRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondWithError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if errs := ValidateStruct(&req); len(errs) > 0 {
		RespondWithValidationErrors(w, errs)
		return
	}

	resp, err := h.service.CreateOverviewCard(r.Context(), customerID, &req)
	if err != nil {
		h.respondWithCreateError(w, r, err, "a card already exists at this position")
		return
	}
	RespondWithCreated(w, resp)
}

func (h *DashboardHandler) GetTimeseriesGraphs(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	resp, err := h.service.GetTimeseriesGraphs(r.Context(), customerID)
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}
	RespondWithSuccess(w, resp)
}

func (h *DashboardHandler) CreateTimeseriesGraph(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	var req dtos.CreateTimeseriesGraphRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondWithError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if errs := ValidateStruct(&req); len(errs) > 0 {
		RespondWithValidationErrors(w, errs)
		return
	}

	resp, err := h.service.CreateTimeseriesGraph(r.Context(), customerID, &req)
	if err != nil {
		h.respondWithCreateError(w, r, err, "a graph already exists at this position")
		return
	}
	RespondWithCreated(w, resp)
}

func (h *DashboardHandler) GetTopCostByDimensionGraphs(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	resp, err := h.service.GetTopCostByDimensionGraphs(r.Context(), customerID)
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}
	RespondWithSuccess(w, resp)
}

func (h *DashboardHandler) CreateTopCostByDimensionGraph(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	var req dtos.CreateTopCostByDimensionGraphRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondWithError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if errs := ValidateStruct(&req); len(errs) > 0 {
		RespondWithValidationErrors(w, errs)
		return
	}

	resp, err := h.service.CreateTopCostByDimensionGraph(r.Context(), customerID, &req)
	if err != nil {
		h.respondWithCreateError(w, r, err, "a graph already exists at this position")
		return
	}
	RespondWithCreated(w, resp)
}

func (h *DashboardHandler) DeleteOverviewCard(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		RespondWithError(w, http.StatusBadRequest, "Invalid ID")
		return
	}

	if err := h.service.DeleteOverviewCard(r.Context(), customerID, id); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			RespondWithError(w, http.StatusNotFound, "Overview card not found")
			return
		}
		RespondWithInternalError(w, r, err)
		return
	}
	RespondWithNoContent(w)
}

func (h *DashboardHandler) DeleteTimeseriesGraph(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		RespondWithError(w, http.StatusBadRequest, "Invalid ID")
		return
	}

	if err := h.service.DeleteTimeseriesGraph(r.Context(), customerID, id); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			RespondWithError(w, http.StatusNotFound, "Timeseries graph not found")
			return
		}
		RespondWithInternalError(w, r, err)
		return
	}
	RespondWithNoContent(w)
}

func (h *DashboardHandler) DeleteTopCostByDimensionGraph(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		RespondWithError(w, http.StatusBadRequest, "Invalid ID")
		return
	}

	if err := h.service.DeleteTopCostByDimensionGraph(r.Context(), customerID, id); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			RespondWithError(w, http.StatusNotFound, "Top cost by dimension graph not found")
			return
		}
		RespondWithInternalError(w, r, err)
		return
	}
	RespondWithNoContent(w)
}

func (h *DashboardHandler) GetUnpricedModels(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	startDate, endDate, errs := parseDateRange(r)
	if len(errs) > 0 {
		RespondWithValidationErrors(w, errs)
		return
	}

	resp, err := h.service.GetUnpricedModels(r.Context(), customerID, startDate, endDate)
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}
	RespondWithSuccess(w, resp)
}

func (h *DashboardHandler) respondWithCreateError(w http.ResponseWriter, r *http.Request, err error, conflictMessage string) {
	var validationErrs service.ValidationErrors
	switch {
	case errors.As(err, &validationErrs):
		RespondWithValidationErrors(w, toValidationErrors(validationErrs))
	case errors.Is(err, repository.ErrConflict):
		RespondWithError(w, http.StatusConflict, conflictMessage)
	default:
		RespondWithInternalError(w, r, err)
	}
}
