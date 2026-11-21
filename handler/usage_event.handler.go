package handler

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/middleware"
	"github.com/LLM-Meter/dashboard-backend/service"
)

const (
	maxEventBodyBytes = 64 << 10
	maxBatchBodyBytes = 2 << 20
	maxBatchEvents    = 500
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
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxEventBodyBytes)
	var req dtos.CreateUsageEventRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondWithDecodeError(w, err)
		return
	}

	result, fieldErrs, err := h.service.CreateEvent(r.Context(), customerID, &req)
	if len(fieldErrs) > 0 {
		RespondWithValidationErrors(w, toValidationErrors(fieldErrs))
		return
	}
	if err != nil {
		log.Printf("create usage event: %v", err)
		RespondWithInternalError(w)
		return
	}

	RespondWithAccepted(w, result)
}

func (h *UsageEventHandler) CreateEventsBatch(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBatchBodyBytes)
	var req dtos.CreateUsageEventBatchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondWithDecodeError(w, err)
		return
	}

	if len(req.Events) == 0 || len(req.Events) > maxBatchEvents {
		RespondWithError(w, http.StatusBadRequest, "events must contain between 1 and 500 items")
		return
	}

	resp, err := h.service.CreateEvents(r.Context(), customerID, req.Events)
	if err != nil {
		log.Printf("create usage events batch: %v", err)
		RespondWithInternalError(w)
		return
	}

	RespondWithSuccess(w, resp)
}

func respondWithDecodeError(w http.ResponseWriter, err error) {
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		RespondWithError(w, http.StatusRequestEntityTooLarge, "Request body too large")
		return
	}
	RespondWithError(w, http.StatusBadRequest, "Invalid request body")
}

func toValidationErrors(fieldErrs []service.FieldError) []ValidationError {
	errs := make([]ValidationError, len(fieldErrs))
	for i, fe := range fieldErrs {
		errs[i] = ValidationError{Field: fe.Field, Message: fe.Message}
	}
	return errs
}
