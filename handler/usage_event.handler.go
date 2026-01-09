package handler

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/LLM-Meter/dashboard-backend/middleware"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/service"
)

type UsageEventHandler struct {
	service service.UsageEventService
}

func NewUsageEventHandler(service service.UsageEventService) *UsageEventHandler {
	return &UsageEventHandler{service: service}
}

func (h *UsageEventHandler) CreateEvent(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		http.Error(w, `{"error":"Unauthorized"}`, http.StatusUnauthorized)
		return
	}

	var req CreateUsageEventRequest
	
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondWithError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	
	if errors := ValidateStruct(&req); len(errors) > 0 {
		RespondWithValidationErrors(w, errors)
		return
	}
	
	event := &models.UsageEvent{
		Timestamp:    time.Now(),
		Model:        req.Model,
		ProviderID:   &req.ProviderID,
		CustomerID:   customerID,
		InputTokens:  req.InputTokens,
		OutputTokens: req.OutputTokens,
		Cost:         req.Cost,
		Currency:     req.Currency,
		Aggregators:  req.Aggregators,
	}
	
	if req.Timestamp != nil {
		event.Timestamp = *req.Timestamp
	}
	
	if event.Currency == "" {
		event.Currency = "USD"
	}
	
	if err := h.service.CreateEvent(r.Context(), event); err != nil {
		RespondWithError(w, http.StatusInternalServerError, err.Error())
		return
	}
	
	RespondWithCreated(w, event)
}

