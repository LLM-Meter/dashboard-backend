package handler

import (
	"net/http"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/middleware"
	"github.com/LLM-Meter/dashboard-backend/response"
	"github.com/LLM-Meter/dashboard-backend/service"
)

var errBatchSize = apperr.Invalid("events must contain between 1 and 500 items")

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
	customerID := middleware.CustomerID(r.Context())

	r.Body = http.MaxBytesReader(w, r.Body, maxEventBodyBytes)
	var req dtos.CreateUsageEventRequest
	if err := decodeJSON(r, &req); err != nil {
		response.Error(w, r, err)
		return
	}

	result, err := h.service.CreateEvent(r.Context(), customerID, &req)
	if err != nil {
		response.Error(w, r, err)
		return
	}

	response.Accepted(w, result)
}

func (h *UsageEventHandler) CreateEventsBatch(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	r.Body = http.MaxBytesReader(w, r.Body, maxBatchBodyBytes)
	var req dtos.CreateUsageEventBatchRequest
	if err := decodeJSON(r, &req); err != nil {
		response.Error(w, r, err)
		return
	}

	if len(req.Events) == 0 || len(req.Events) > maxBatchEvents {
		response.Error(w, r, errBatchSize)
		return
	}

	resp, err := h.service.CreateEvents(r.Context(), customerID, req.Events)
	if err != nil {
		response.Error(w, r, err)
		return
	}

	response.OK(w, resp)
}
