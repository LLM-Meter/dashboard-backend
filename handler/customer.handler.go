package handler

import (
	"encoding/json"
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

func (h *CustomerHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req RegisterCustomerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"Invalid request body"}`, http.StatusBadRequest)
		return
	}

	if errors := ValidateStruct(&req); len(errors) > 0 {
		RespondWithValidationErrors(w, errors)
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
	if err != nil {
		http.Error(w, `{"error":"Failed to register customer"}`, http.StatusInternalServerError)
		return
	}

	response := RegisterCustomerResponse{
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
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(response)
}

func (h *CustomerHandler) GetMe(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		http.Error(w, `{"error":"Unauthorized"}`, http.StatusUnauthorized)
		return
	}

	customer, err := h.service.GetByID(r.Context(), customerID)
	if err != nil {
		http.Error(w, `{"error":"Failed to get customer details"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(customer)
}

func (h *CustomerHandler) RegenerateAPIKey(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		http.Error(w, `{"error":"Unauthorized"}`, http.StatusUnauthorized)
		return
	}

	newAPIKey, err := h.service.RegenerateAPIKey(r.Context(), customerID)
	if err != nil {
		http.Error(w, `{"error":"Failed to regenerate API key"}`, http.StatusInternalServerError)
		return
	}

	response := RegenerateAPIKeyResponse{
		APIKey:  newAPIKey,
		Message: "API key regenerated successfully. Old key is now invalid.",
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

func (h *CustomerHandler) Update(w http.ResponseWriter, r *http.Request) {
	customerID, ok := middleware.GetCustomerID(r.Context())
	if !ok {
		http.Error(w, `{"error":"Unauthorized"}`, http.StatusUnauthorized)
		return
	}

	var req UpdateCustomerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"Invalid request body"}`, http.StatusBadRequest)
		return
	}

	if errors := ValidateStruct(&req); len(errors) > 0 {
		RespondWithValidationErrors(w, errors)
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

	err := h.service.Update(r.Context(), customer)
	if err != nil {
		http.Error(w, `{"error":"Failed to update customer"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"message": "Customer updated successfully"})
}

