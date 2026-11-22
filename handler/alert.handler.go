package handler

import (
	"net/http"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/middleware"
	"github.com/LLM-Meter/dashboard-backend/response"
	"github.com/LLM-Meter/dashboard-backend/service"
)

type AlertHandler struct {
	service service.AlertService
}

func NewAlertHandler(service service.AlertService) *AlertHandler {
	return &AlertHandler{service: service}
}

func (h *AlertHandler) ListRules(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	resp, err := h.service.ListRules(r.Context(), customerID)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.OK(w, resp)
}

func (h *AlertHandler) CreateRule(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	var req dtos.AlertRuleRequest
	if err := decodeJSON(r, &req); err != nil {
		response.Error(w, r, err)
		return
	}
	if err := validateStruct(&req); err != nil {
		response.Error(w, r, err)
		return
	}

	resp, err := h.service.CreateRule(r.Context(), customerID, &req)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.Created(w, resp)
}

func (h *AlertHandler) UpdateRule(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	id, err := pathID(r)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	var req dtos.AlertRuleRequest
	if err := decodeJSON(r, &req); err != nil {
		response.Error(w, r, err)
		return
	}
	if err := validateStruct(&req); err != nil {
		response.Error(w, r, err)
		return
	}

	resp, err := h.service.UpdateRule(r.Context(), customerID, id, &req)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.OK(w, resp)
}

func (h *AlertHandler) DeleteRule(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	id, err := pathID(r)
	if err != nil {
		response.Error(w, r, err)
		return
	}

	if err := h.service.DeleteRule(r.Context(), customerID, id); err != nil {
		response.Error(w, r, err)
		return
	}
	response.NoContent(w)
}

func (h *AlertHandler) ListAlerts(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	filter, errs := parseAlertListFilter(r)
	if len(errs) > 0 {
		response.Error(w, r, apperr.Validation(errs))
		return
	}

	resp, err := h.service.ListAlerts(r.Context(), customerID, filter)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.OK(w, resp)
}

func (h *AlertHandler) Summary(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	resp, err := h.service.Summary(r.Context(), customerID)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.OK(w, resp)
}

func (h *AlertHandler) ResolveAlert(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	id, err := pathID(r)
	if err != nil {
		response.Error(w, r, err)
		return
	}

	resp, err := h.service.ResolveAlert(r.Context(), customerID, id)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.OK(w, resp)
}
