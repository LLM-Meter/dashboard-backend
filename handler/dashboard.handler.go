package handler

import (
	"net/http"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/middleware"
	"github.com/LLM-Meter/dashboard-backend/response"
	"github.com/LLM-Meter/dashboard-backend/service"
	"github.com/go-chi/chi/v5"
)

type DashboardHandler struct {
	service service.DashboardService
}

func NewDashboardHandler(service service.DashboardService) *DashboardHandler {
	return &DashboardHandler{service: service}
}

func (h *DashboardHandler) GetTotalCostTimeseries(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	start, end, errs := parseDateRange(r)
	if len(errs) > 0 {
		response.Error(w, r, apperr.Validation(errs))
		return
	}
	req := dtos.TotalCostTimeseriesRequest{StartDate: start, EndDate: end}

	resp, err := h.service.GetTotalCostTimeseries(r.Context(), customerID, &req)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.OK(w, resp)
}

func (h *DashboardHandler) GetLLMModels(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	resp, err := h.service.GetLLMModels(r.Context(), customerID)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.OK(w, resp)
}

func (h *DashboardHandler) GetAggregators(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	resp, err := h.service.GetAggregators(r.Context(), customerID)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.OK(w, resp)
}

func (h *DashboardHandler) GetAggregatorValues(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	resp, err := h.service.GetAggregatorValues(r.Context(), customerID, chi.URLParam(r, "name"))
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.OK(w, resp)
}

func (h *DashboardHandler) GetWidgets(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	resp, err := h.service.GetWidgets(r.Context(), customerID)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.OK(w, resp)
}

func (h *DashboardHandler) CreateWidget(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	var req dtos.CreateWidgetRequest
	if err := decodeJSON(r, &req); err != nil {
		response.Error(w, r, err)
		return
	}
	if err := validateStruct(&req); err != nil {
		response.Error(w, r, err)
		return
	}

	resp, err := h.service.CreateWidget(r.Context(), customerID, &req)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.Created(w, resp)
}

func (h *DashboardHandler) DeleteWidget(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	id, err := pathID(r)
	if err != nil {
		response.Error(w, r, err)
		return
	}

	if err := h.service.DeleteWidget(r.Context(), customerID, id); err != nil {
		response.Error(w, r, err)
		return
	}
	response.NoContent(w)
}

func (h *DashboardHandler) GetWidgetData(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	id, err := pathID(r)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	start, end, errs := parseDateRange(r)
	if len(errs) > 0 {
		response.Error(w, r, apperr.Validation(errs))
		return
	}

	resp, err := h.service.GetWidgetData(r.Context(), customerID, id, start, end)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.OK(w, resp)
}

func (h *DashboardHandler) GetUnpricedModels(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	startDate, endDate, errs := parseDateRange(r)
	if len(errs) > 0 {
		response.Error(w, r, apperr.Validation(errs))
		return
	}

	resp, err := h.service.GetUnpricedModels(r.Context(), customerID, startDate, endDate)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.OK(w, resp)
}
