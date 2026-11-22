package middleware

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/auth"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
	"github.com/LLM-Meter/dashboard-backend/response"
)

type contextKey string

const CustomerIDKey contextKey = "customer_id"

var (
	errMissingAuthHeader = apperr.Unauthorized("Missing authorization header")
	errBadAuthHeader     = apperr.Unauthorized("Invalid authorization header format. Use: Bearer <token>")
	errInvalidSession    = apperr.Unauthorized("Invalid or expired session")
	errInvalidAPIKey     = apperr.Unauthorized("Invalid API key")
	errAccountInactive   = apperr.Forbidden("Account is inactive")
)

const (
	lastUsedWriteInterval = 60 * time.Second
	lastUsedWriteTimeout  = 5 * time.Second
)

// AuthMiddleware authenticates requests and stores the customer ID in the request context.
// RequireSession accepts dashboard login tokens; RequireAPIKey accepts ingestion API keys.
type AuthMiddleware struct {
	customerRepo repository.CustomerRepository
	tokens       *auth.TokenIssuer
	// lastUsedWrites maps customer ID to the time of the last last_used_at write.
	lastUsedWrites sync.Map
}

func NewAuthMiddleware(customerRepo repository.CustomerRepository, tokens *auth.TokenIssuer) *AuthMiddleware {
	return &AuthMiddleware{
		customerRepo: customerRepo,
		tokens:       tokens,
	}
}

func (m *AuthMiddleware) RequireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearerToken(w, r)
		if !ok {
			return
		}

		customerID, err := m.tokens.Parse(token)
		if err != nil {
			response.Error(w, r, errInvalidSession)
			return
		}

		customer, err := m.customerRepo.FindByID(r.Context(), customerID)
		if errors.Is(err, repository.ErrNotFound) {
			response.Error(w, r, errInvalidSession)
			return
		}
		m.serveCustomer(w, r, next, customer, err)
	})
}

func (m *AuthMiddleware) RequireAPIKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiKey, ok := bearerToken(w, r)
		if !ok {
			return
		}

		customer, err := m.customerRepo.FindByAPIKey(r.Context(), apiKey)
		if errors.Is(err, repository.ErrNotFound) {
			response.Error(w, r, errInvalidAPIKey)
			return
		}
		if err == nil && customer.IsActive {
			m.touchLastUsed(customer.ID)
		}
		m.serveCustomer(w, r, next, customer, err)
	})
}

// bearerToken extracts the credential from "Authorization: Bearer <credential>",
// writing a 401 and returning false when it is missing or malformed.
func bearerToken(w http.ResponseWriter, r *http.Request) (string, bool) {
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" {
		response.Error(w, r, errMissingAuthHeader)
		return "", false
	}
	credential := strings.TrimPrefix(authHeader, "Bearer ")
	if credential == authHeader || credential == "" {
		response.Error(w, r, errBadAuthHeader)
		return "", false
	}
	return credential, true
}

func (m *AuthMiddleware) serveCustomer(w http.ResponseWriter, r *http.Request, next http.Handler, customer *models.Customer, lookupErr error) {
	if lookupErr != nil {
		response.Error(w, r, fmt.Errorf("authenticate: %w", lookupErr))
		return
	}
	if !customer.IsActive {
		response.Error(w, r, errAccountInactive)
		return
	}
	ctx := context.WithValue(r.Context(), CustomerIDKey, customer.ID)
	next.ServeHTTP(w, r.WithContext(ctx))
}

func (m *AuthMiddleware) touchLastUsed(customerID int64) {
	now := time.Now()
	if last, ok := m.lastUsedWrites.Load(customerID); ok && now.Sub(last.(time.Time)) < lastUsedWriteInterval {
		return
	}
	m.lastUsedWrites.Store(customerID, now)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), lastUsedWriteTimeout)
		defer cancel()
		if err := m.customerRepo.UpdateLastUsedAt(ctx, customerID); err != nil {
			slog.Warn("failed to update last_used_at", "customer_id", customerID, "error", err)
		}
	}()
}

// CustomerID returns the authenticated customer's ID. It must only be called from handlers
// mounted behind RequireSession or RequireAPIKey; anywhere else is a programming error.
func CustomerID(ctx context.Context) int64 {
	customerID, ok := ctx.Value(CustomerIDKey).(int64)
	if !ok {
		panic("middleware.CustomerID called on a route without auth middleware")
	}
	return customerID
}
