package handler

import (
	"fmt"
	"net/http"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/dtos"
	"github.com/LLM-Meter/dashboard-backend/middleware"
	"github.com/LLM-Meter/dashboard-backend/response"
	"github.com/LLM-Meter/dashboard-backend/service"
)

var errCardCount = apperr.Invalid("Cards must be between 1 and 5")

type DashboardHandler struct {
	service service.DashboardService
}

func NewDashboardHandler(service service.DashboardService) *DashboardHandler {
	return &DashboardHandler{service: service}
}

func (h *DashboardHandler) GetCostOverview(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	var req dtos.CostOverviewRequest
	if err := decodeJSON(r, &req); err != nil {
		response.Error(w, r, err)
		return
	}

	errs := validateDateRange(req.StartDate, req.EndDate)
	errs = append(errs, fieldErrors(&req)...)
	for i, card := range req.Cards {
		switch {
		case card.CardType == "provider" && card.ProviderName == "":
			errs = append(errs, apperr.Field(fmt.Sprintf("cards[%d].provider_name", i), "provider_name is required for provider cards"))
		case card.CardType == "dimension" && card.DimensionName == "":
			errs = append(errs, apperr.Field(fmt.Sprintf("cards[%d].dimension_name", i), "dimension_name is required for dimension cards"))
		}
	}
	if len(errs) > 0 {
		response.Error(w, r, apperr.Validation(errs))
		return
	}

	if len(req.Cards) == 0 || len(req.Cards) > 5 {
		response.Error(w, r, errCardCount)
		return
	}

	resp, err := h.service.GetCostOverview(r.Context(), customerID, &req)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.OK(w, resp)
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

func (h *DashboardHandler) GetAICostTimeseriesByDimension(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	start, end, errs := parseDateRange(r)
	dimension, dimErrs := parseDimension(r)
	errs = append(errs, dimErrs...)
	if len(errs) > 0 {
		response.Error(w, r, apperr.Validation(errs))
		return
	}
	req := dtos.AICostTimeseriesByDimensionRequest{StartDate: start, EndDate: end, Dimension: dimension}

	resp, err := h.service.GetAICostTimeseriesByDimension(r.Context(), customerID, &req)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.OK(w, resp)
}

func (h *DashboardHandler) GetTotalAICostByDimension(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	start, end, errs := parseDateRange(r)
	dimension, dimErrs := parseDimension(r)
	errs = append(errs, dimErrs...)
	if len(errs) > 0 {
		response.Error(w, r, apperr.Validation(errs))
		return
	}
	req := dtos.TotalAICostByDimensionRequest{StartDate: start, EndDate: end, Dimension: dimension}

	resp, err := h.service.GetTotalAICostByDimension(r.Context(), customerID, &req)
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

func (h *DashboardHandler) GetOverviewCards(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	resp, err := h.service.GetOverviewCards(r.Context(), customerID)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.OK(w, resp)
}

func (h *DashboardHandler) CreateOverviewCard(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	var req dtos.CreateOverviewCardRequest
	if err := decodeJSON(r, &req); err != nil {
		response.Error(w, r, err)
		return
	}
	if err := validateStruct(&req); err != nil {
		response.Error(w, r, err)
		return
	}

	resp, err := h.service.CreateOverviewCard(r.Context(), customerID, &req)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.Created(w, resp)
}

func (h *DashboardHandler) GetTimeseriesGraphs(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	resp, err := h.service.GetTimeseriesGraphs(r.Context(), customerID)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.OK(w, resp)
}

func (h *DashboardHandler) CreateTimeseriesGraph(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	var req dtos.CreateTimeseriesGraphRequest
	if err := decodeJSON(r, &req); err != nil {
		response.Error(w, r, err)
		return
	}
	if err := validateStruct(&req); err != nil {
		response.Error(w, r, err)
		return
	}

	resp, err := h.service.CreateTimeseriesGraph(r.Context(), customerID, &req)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.Created(w, resp)
}

func (h *DashboardHandler) GetTopCostByDimensionGraphs(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	resp, err := h.service.GetTopCostByDimensionGraphs(r.Context(), customerID)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.OK(w, resp)
}

func (h *DashboardHandler) CreateTopCostByDimensionGraph(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	var req dtos.CreateTopCostByDimensionGraphRequest
	if err := decodeJSON(r, &req); err != nil {
		response.Error(w, r, err)
		return
	}
	if err := validateStruct(&req); err != nil {
		response.Error(w, r, err)
		return
	}

	resp, err := h.service.CreateTopCostByDimensionGraph(r.Context(), customerID, &req)
	if err != nil {
		response.Error(w, r, err)
		return
	}
	response.Created(w, resp)
}

func (h *DashboardHandler) DeleteOverviewCard(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	id, err := pathID(r)
	if err != nil {
		response.Error(w, r, err)
		return
	}

	if err := h.service.DeleteOverviewCard(r.Context(), customerID, id); err != nil {
		response.Error(w, r, err)
		return
	}
	response.NoContent(w)
}

func (h *DashboardHandler) DeleteTimeseriesGraph(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	id, err := pathID(r)
	if err != nil {
		response.Error(w, r, err)
		return
	}

	if err := h.service.DeleteTimeseriesGraph(r.Context(), customerID, id); err != nil {
		response.Error(w, r, err)
		return
	}
	response.NoContent(w)
}

func (h *DashboardHandler) DeleteTopCostByDimensionGraph(w http.ResponseWriter, r *http.Request) {
	customerID := middleware.CustomerID(r.Context())

	id, err := pathID(r)
	if err != nil {
		response.Error(w, r, err)
		return
	}

	if err := h.service.DeleteTopCostByDimensionGraph(r.Context(), customerID, id); err != nil {
		response.Error(w, r, err)
		return
	}
	response.NoContent(w)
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
