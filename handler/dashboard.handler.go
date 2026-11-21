package handler

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/middleware"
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
		RespondWithInternalError(w, r, err)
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
		RespondWithInternalError(w, r, err)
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
		RespondWithInternalError(w, r, err)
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
		RespondWithError(w, http.StatusNotFound, "Overview card not found")
		return
	}
	RespondWithSuccess(w, nil)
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
		RespondWithError(w, http.StatusNotFound, "Timeseries graph not found")
		return
	}
	RespondWithSuccess(w, nil)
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
		RespondWithError(w, http.StatusNotFound, "Top cost by dimension graph not found")
		return
	}
	RespondWithSuccess(w, nil)
}

const maxUnpricedRangeDays = 366

func (h *DashboardHandler) GetUnpricedModels(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	startDate := r.URL.Query().Get("start_date")
	endDate := r.URL.Query().Get("end_date")
	var errs []ValidationError
	start, err := time.Parse(time.DateOnly, startDate)
	if err != nil {
		errs = append(errs, ValidationError{Field: "start_date", Message: "start_date is required and must be YYYY-MM-DD"})
	}
	end, err := time.Parse(time.DateOnly, endDate)
	if err != nil {
		errs = append(errs, ValidationError{Field: "end_date", Message: "end_date is required and must be YYYY-MM-DD"})
	}
	if len(errs) == 0 {
		switch days := int(end.Sub(start).Hours()/24) + 1; {
		case end.Before(start):
			errs = append(errs, ValidationError{Field: "end_date", Message: "end_date must be on or after start_date"})
		case days > maxUnpricedRangeDays:
			errs = append(errs, ValidationError{Field: "end_date", Message: "date range must be at most 366 days"})
		}
	}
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
