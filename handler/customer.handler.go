package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/LLM-Meter/dashboard-backend/middleware"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/service"
)

type CustomerHandler struct {
	service service.CustomerService
}

func NewCustomerHandler(service service.CustomerService) *CustomerHandler {
	return &CustomerHandler{
		service: service,
	}
}

type UpdateCustomerRequest struct {
	Name    string `json:"name" validate:"required,min=2,max=255"`
	Phone   string `json:"phone" validate:"omitempty,max=50"`
	Address string `json:"address" validate:"omitempty,max=500"`
	City    string `json:"city" validate:"omitempty,max=100"`
	State   string `json:"state" validate:"omitempty,max=100"`
	Zip     string `json:"zip" validate:"omitempty,max=20"`
	Country string `json:"country" validate:"omitempty,max=100"`
}

type UpdateCustomerResponse struct {
	Message string `json:"message"`
}

func (h *CustomerHandler) GetMe(w http.ResponseWriter, r *http.Request) {
	customer, err := h.service.GetByID(r.Context(), middleware.CustomerID(r.Context()))
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}

	RespondWithSuccess(w, customer)
}

func (h *CustomerHandler) CreateAPIKey(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.CreateAPIKey(r.Context(), middleware.CustomerID(r.Context()))
	if errors.Is(err, service.ErrAPIKeyExists) {
		RespondWithError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}

	RespondWithCreated(w, result)
}

func (h *CustomerHandler) RotateAPIKey(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.RotateAPIKey(r.Context(), middleware.CustomerID(r.Context()))
	if errors.Is(err, service.ErrNoAPIKey) {
		RespondWithError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}

	RespondWithSuccess(w, result)
}

func (h *CustomerHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req UpdateCustomerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondWithError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if errs := ValidateStruct(&req); len(errs) > 0 {
		RespondWithValidationErrors(w, errs)
		return
	}

	customer := &models.Customer{
		ID:      middleware.CustomerID(r.Context()),
		Name:    req.Name,
		Phone:   req.Phone,
		Address: req.Address,
		City:    req.City,
		State:   req.State,
		Zip:     req.Zip,
		Country: req.Country,
	}

	if err := h.service.Update(r.Context(), customer); err != nil {
		RespondWithInternalError(w, r, err)
		return
	}

	RespondWithSuccess(w, UpdateCustomerResponse{Message: "Customer updated successfully"})
}
