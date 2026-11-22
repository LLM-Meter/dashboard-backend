package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/LLM-Meter/dashboard-backend/auth"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/service"
)

type AuthHandler struct {
	service service.CustomerService
	tokens  *auth.TokenIssuer
}

func NewAuthHandler(service service.CustomerService, tokens *auth.TokenIssuer) *AuthHandler {
	return &AuthHandler{service: service, tokens: tokens}
}

// Passwords are capped at 72 bytes because bcrypt ignores anything longer.
type RegisterRequest struct {
	Name     string `json:"name" validate:"required,min=2,max=255"`
	Email    string `json:"email" validate:"required,email,max=255"`
	Password string `json:"password" validate:"required,min=8,max=72"`
	Phone    string `json:"phone" validate:"omitempty,max=50"`
	Address  string `json:"address" validate:"omitempty,max=500"`
	City     string `json:"city" validate:"omitempty,max=100"`
	State    string `json:"state" validate:"omitempty,max=100"`
	Zip      string `json:"zip" validate:"omitempty,max=20"`
	Country  string `json:"country" validate:"omitempty,max=100"`
}

type LoginRequest struct {
	Email    string `json:"email" validate:"required,email"`
	Password string `json:"password" validate:"required,max=72"`
}

type SessionResponse struct {
	Token     string                  `json:"token"`
	ExpiresAt time.Time               `json:"expires_at"`
	Customer  models.CustomerResponse `json:"customer"`
}

func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req RegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondWithError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	req.Email = strings.TrimSpace(req.Email)
	if errs := ValidateStruct(&req); len(errs) > 0 {
		RespondWithValidationErrors(w, errs)
		return
	}

	customer, err := h.service.Register(r.Context(), &models.Customer{
		Name:    req.Name,
		Email:   req.Email,
		Phone:   req.Phone,
		Address: req.Address,
		City:    req.City,
		State:   req.State,
		Zip:     req.Zip,
		Country: req.Country,
	}, req.Password)
	if errors.Is(err, service.ErrEmailTaken) {
		RespondWithError(w, http.StatusConflict, "an account with this email already exists")
		return
	}
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}

	session, err := h.newSession(customer)
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}
	RespondWithCreated(w, session)
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondWithError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	req.Email = strings.TrimSpace(req.Email)
	if errs := ValidateStruct(&req); len(errs) > 0 {
		RespondWithValidationErrors(w, errs)
		return
	}

	customer, err := h.service.Login(r.Context(), req.Email, req.Password)
	switch {
	case errors.Is(err, service.ErrInvalidCredentials):
		RespondWithError(w, http.StatusUnauthorized, "Invalid email or password")
		return
	case errors.Is(err, service.ErrAccountInactive):
		RespondWithError(w, http.StatusForbidden, "Account is inactive")
		return
	case err != nil:
		RespondWithInternalError(w, r, err)
		return
	}

	session, err := h.newSession(customer)
	if err != nil {
		RespondWithInternalError(w, r, err)
		return
	}
	RespondWithSuccess(w, session)
}

func (h *AuthHandler) newSession(customer *models.Customer) (SessionResponse, error) {
	token, expiresAt, err := h.tokens.Issue(customer.ID)
	if err != nil {
		return SessionResponse{}, err
	}
	return SessionResponse{
		Token:     token,
		ExpiresAt: expiresAt,
		Customer:  models.NewCustomerResponse(customer),
	}, nil
}
