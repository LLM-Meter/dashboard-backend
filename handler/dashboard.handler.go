package handler

import (
	"github.com/LLM-Meter/dashboard-backend/service"
)

type DashboardHandler struct {
	service service.DashboardService
}

func NewDashboardHandler(service service.DashboardService) *DashboardHandler {
	return &DashboardHandler{service: service}
}

// func (h *DashboardHandler) GetTopCosts(w http.ResponseWriter, r *http.Request) {
// 	customerID, ok := middleware.GetCustomerID(r.Context())
// 	if !ok {
// 		http.Error(w, `{"error":"Unauthorized"}`, http.StatusUnauthorized)
// 		return
// 	}

// 	req := GetTopCostsRequest{
// 		AggregatorName: r.URL.Query().Get("aggregator_name"),
// 		StartDate:      r.URL.Query().Get("start_date"),
// 		EndDate:        r.URL.Query().Get("end_date"),
// 		Limit:          10,
// 	}

// 	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
// 		limit, err := strconv.Atoi(limitStr)
// 		if err == nil {
// 			req.Limit = limit
// 		}
// 	}

// 	if errors := ValidateStruct(&req); len(errors) > 0 {
// 		RespondWithValidationErrors(w, errors)
// 		return
// 	}

// 	var startDate, endDate time.Time
// 	if req.StartDate != "" {
// 		startDate, _ = time.Parse("2006-01-02", req.StartDate)
// 	}
// 	if req.EndDate != "" {
// 		endDate, _ = time.Parse("2006-01-02", req.EndDate)
// 	}

// 	results, err := h.service.GetTopCostsByAggregator(r.Context(), customerID, req.AggregatorName, startDate, endDate, req.Limit)
// 	if err != nil {
// 		RespondWithError(w, http.StatusInternalServerError, err.Error())
// 		return
// 	}

// 	RespondWithSuccess(w, map[string]interface{}{
// 		"items": results,
// 		"count": len(results),
// 	})
// }
