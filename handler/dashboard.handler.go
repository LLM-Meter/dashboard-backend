package handler

import (
	"encoding/json"
	"net/http"

	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/middleware"
	"github.com/LLM-Meter/dashboard-backend/service"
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

	if errs := ValidateStruct(&req); len(errs) > 0 {
		RespondWithValidationErrors(w, errs)
		return
	}

	if len(req.Cards) == 0 || len(req.Cards) > 5 {
		RespondWithError(w, http.StatusBadRequest, "Cards must be between 1 and 5")
		return
	}

	resp, err := h.service.GetCostOverview(r.Context(), customerID, &req)
	if err != nil {
		RespondWithInternalError(w)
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

	var req dtos.TotalCostTimeseriesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondWithError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if errs := ValidateStruct(&req); len(errs) > 0 {
		RespondWithValidationErrors(w, errs)
		return
	}

	resp, err := h.service.GetTotalCostTimeseries(r.Context(), customerID, &req)
	if err != nil {
		RespondWithInternalError(w)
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

	var req dtos.AICostTimeseriesByDimensionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondWithError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if errs := ValidateStruct(&req); len(errs) > 0 {
		RespondWithValidationErrors(w, errs)
		return
	}

	resp, err := h.service.GetAICostTimeseriesByDimension(r.Context(), customerID, &req)
	if err != nil {
		RespondWithInternalError(w)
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

	var req dtos.TotalAICostByDimensionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondWithError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if errs := ValidateStruct(&req); len(errs) > 0 {
		RespondWithValidationErrors(w, errs)
		return
	}

	resp, err := h.service.GetTotalAICostByDimension(r.Context(), customerID, &req)
	if err != nil {
		RespondWithInternalError(w)
		return
	}
	RespondWithSuccess(w, resp)
}
