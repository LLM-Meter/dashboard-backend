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

type RegisterCustomerRequest struct {
	Name    string `json:"name" validate:"required,min=2,max=255"`
	Email   string `json:"email" validate:"required,email"`
	Phone   string `json:"phone" validate:"omitempty,max=50"`
	Address string `json:"address" validate:"omitempty,max=500"`
	City    string `json:"city" validate:"omitempty,max=100"`
	State   string `json:"state" validate:"omitempty,max=100"`
	Zip     string `json:"zip" validate:"omitempty,max=20"`
	Country string `json:"country" validate:"omitempty,max=100"`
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

type RegisterCustomerResponse struct {
	Customer models.CustomerResponse `json:"customer"`
	APIKey   string                  `json:"api_key"`
	Message  string                  `json:"message"`
}

type RegenerateAPIKeyResponse struct {
	APIKey  string `json:"api_key"`
	Message string `json:"message"`
}

type UpdateCustomerResponse struct {
	Message string `json:"message"`
}

func (h *CustomerHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req RegisterCustomerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondWithError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if errs := ValidateStruct(&req); len(errs) > 0 {
		RespondWithValidationErrors(w, errs)
		return
	}

	customer := &models.Customer{
		Name:    req.Name,
		Email:   req.Email,
		Phone:   req.Phone,
		Address: req.Address,
		City:    req.City,
		State:   req.State,
		Zip:     req.Zip,
		Country: req.Country,
	}

	result, err := h.service.Register(r.Context(), customer)
	if errors.Is(err, service.ErrEmailTaken) {
		RespondWithError(w, http.StatusConflict, "an account with this email already exists")
		return
	}
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}

	RespondWithCreated(w, RegisterCustomerResponse{
		Customer: models.CustomerResponse{
			ID:        result.ID,
			Name:      result.Name,
			Email:     result.Email,
			Phone:     result.Phone,
			Address:   result.Address,
			City:      result.City,
			State:     result.State,
			Zip:       result.Zip,
			Country:   result.Country,
			IsActive:  result.IsActive,
			CreatedAt: result.CreatedAt,
			UpdatedAt: result.UpdatedAt,
		},
		APIKey:  result.APIKey,
		Message: "Customer registered successfully. Please save your API key securely.",
	})
}

func (h *CustomerHandler) GetMe(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	customer, err := h.service.GetByID(r.Context(), customerID)
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}

	RespondWithSuccess(w, customer)
}

func (h *CustomerHandler) RegenerateAPIKey(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	newAPIKey, err := h.service.RegenerateAPIKey(r.Context(), customerID)
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}

	RespondWithSuccess(w, RegenerateAPIKeyResponse{
		APIKey:  newAPIKey,
		Message: "API key regenerated successfully. Old key is now invalid.",
	})
}

func (h *CustomerHandler) Update(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		RespondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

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
		ID:      customerID,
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
