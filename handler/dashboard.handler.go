package handler

import (
	"net/http"
	"strconv"
	"time"

	"github.com/LLM-Meter/dashboard-backend/service"
	"github.com/go-chi/chi/v5"
)

type DashboardHandler struct {
	service service.DashboardService
}

func NewDashboardHandler(service service.DashboardService) *DashboardHandler {
	return &DashboardHandler{service: service}
}

func (h *DashboardHandler) GetTopCosts(w http.ResponseWriter, r *http.Request) {
	customerIDStr := chi.URLParam(r, "customer_id")
	customerID, err := strconv.ParseInt(customerIDStr, 10, 64)
	if err != nil {
		RespondWithError(w, http.StatusBadRequest, "Invalid customer_id")
		return
	}
	
	aggregatorName := chi.URLParam(r, "aggregator_name")
	
	req := GetTopCostsRequest{
		CustomerID:     customerID,
		AggregatorName: aggregatorName,
		StartDate:      r.URL.Query().Get("start_date"),
		EndDate:        r.URL.Query().Get("end_date"),
		Limit:          5,
	}
	
	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		limit, err := strconv.Atoi(limitStr)
		if err == nil {
			req.Limit = limit
		}
	}
	
	if errors := ValidateStruct(&req); len(errors) > 0 {
		RespondWithValidationErrors(w, errors)
		return
	}
	
	var startDate, endDate time.Time
	if req.StartDate != "" {
		startDate, _ = time.Parse("2006-01-02", req.StartDate)
	}
	if req.EndDate != "" {
		endDate, _ = time.Parse("2006-01-02", req.EndDate)
	}
	
	results, err := h.service.GetTopCostsByAggregator(r.Context(), customerID, aggregatorName, startDate, endDate, req.Limit)
	if err != nil {
		RespondWithError(w, http.StatusInternalServerError, err.Error())
		return
	}
	
	RespondWithSuccess(w, map[string]interface{}{
		"items": results,
		"count": len(results),
	})
}

